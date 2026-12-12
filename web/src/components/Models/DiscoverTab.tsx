import { useCallback, useEffect, useRef, useState } from "react";
import { Download, Lock } from "lucide-react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import rehypeRaw from "rehype-raw";
import rehypeSanitize from "rehype-sanitize";
import { api } from "@/api/client";
import type {
  CatalogFile,
  CatalogModel,
  LocalCatalogFormat,
  LocalCatalogQuery,
  LocalCatalogSort,
  LocalCatalogTrust,
  StartLocalDownloadRequest,
} from "@/api/types";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import MarkdownLink from "@/components/common/MarkdownLink";
import { cn } from "@/lib/utils";
import type { LocalDownloadsStore } from "./useLocalDownloads";
import {
  describeCatalogError,
  errorMessage,
  FORMAT_LABEL,
  formatCount,
  formatGB,
  formatSize,
  isActiveDownload,
  wholeGB,
} from "./format";

/** Results per page; the server's `next` cursor drives paging. */
const PAGE_SIZE = 30;
const SEARCH_DEBOUNCE_MS = 300;

const FORMAT_OPTIONS: LocalCatalogFormat[] = ["gguf", "gguf/mlx", "mlx"];

const SORT_OPTIONS: { value: LocalCatalogSort; label: string }[] = [
  { value: "downloads", label: "Most downloaded" },
  { value: "likes", label: "Most liked" },
  { value: "trending", label: "Trending" },
];

/** Fixed display order, whatever order the server lists the trust values in. */
const TRUST_ORDER: LocalCatalogTrust[] = ["verified", "official", "converter"];

const TRUST_INFO: Record<LocalCatalogTrust, { label: string; help: string }> = {
  verified: {
    label: "Verified",
    help: "The publisher is a verified Hugging Face account or organization.",
  },
  official: {
    label: "Official",
    help: "Published by the model's own developer.",
  },
  converter: {
    label: "Popular converter",
    help: "A widely used community repo that converts models into local formats. The weights are not from the original developer.",
  },
};

interface ListState {
  status: "idle" | "loading" | "ready" | "error";
  models: CatalogModel[];
  next: string;
  error: string;
}

interface SelectedRepo {
  repo: string;
  /** The format the repo is read as. MLX rows are read-only. */
  format: Exclude<LocalCatalogFormat, "gguf/mlx">;
}

interface FilesState {
  status: "idle" | "loading" | "ready" | "error";
  files: CatalogFile[];
  downloadsSupported: boolean;
  /** This machine's total memory, 0 when unknown. */
  memoryBytes: number;
  error: string;
}

interface CardState {
  status: "idle" | "loading" | "ready" | "error";
  markdown: string;
  error: string;
}

const IDLE_FILES: FilesState = { status: "idle", files: [], downloadsSupported: false, memoryBytes: 0, error: "" };
const IDLE_CARD: CardState = { status: "idle", markdown: "", error: "" };

interface ArchState {
  status: "idle" | "loading" | "ready" | "error";
  architecture: string;
  moe: boolean;
  error: string;
}

const IDLE_ARCH: ArchState = { status: "idle", architecture: "", moe: false, error: "" };

type CatalogFit = NonNullable<CatalogFile["fit"]>;

const GB_HELP_PREFIX = "Estimate from the file size and this machine's memory";

const FIT_INFO: Record<CatalogFit, { label: string; variant: "secondary" | "destructive"; className?: string }> = {
  full: {
    label: "Full GPU Offload Possible",
    variant: "secondary",
    className: "border-transparent bg-green-500/15 text-green-700 hover:bg-green-500/20 dark:text-green-400",
  },
  partial: { label: "Partial GPU Offload", variant: "secondary" },
  too_large: { label: "Exceeds this machine's memory", variant: "destructive" },
};

export interface DiscoverTabProps {
  downloads: LocalDownloadsStore;
}

/** Search the Hugging Face catalog, pick a repo, download one of its files. */
export function DiscoverTab({ downloads }: DiscoverTabProps) {
  const [query, setQuery] = useState("");
  const [debouncedQuery, setDebouncedQuery] = useState("");
  const [format, setFormat] = useState<LocalCatalogFormat>("gguf");
  const [sort, setSort] = useState<LocalCatalogSort>("downloads");
  // Bumped by the Retry button to re-run the current search.
  const [attempt, setAttempt] = useState(0);

  const [list, setList] = useState<ListState>({ status: "idle", models: [], next: "", error: "" });
  const [loadingMore, setLoadingMore] = useState(false);
  const [moreError, setMoreError] = useState("");
  // The controller for whichever catalog list request is current (search or
  // load-more). Aborting it on a query change is what keeps a slow old page
  // from landing in the new results.
  const listController = useRef<AbortController | null>(null);

  const [selected, setSelected] = useState<SelectedRepo | null>(null);
  const selectedRef = useRef<SelectedRepo | null>(null);
  const [filesState, setFilesState] = useState<FilesState>(IDLE_FILES);
  const fileController = useRef<AbortController | null>(null);
  // The model card loads alongside the file list, on its own controller, so a
  // slow or failed card never blocks the files.
  const [cardState, setCardState] = useState<CardState>(IDLE_CARD);
  const cardController = useRef<AbortController | null>(null);
  // The GGUF architecture loads the same way: its own controller, so a slow or
  // failed lookup never blocks the files or the card.
  const [archState, setArchState] = useState<ArchState>(IDLE_ARCH);
  const archController = useRef<AbortController | null>(null);

  const [downloadBusy, setDownloadBusy] = useState<string | null>(null);
  const [downloadError, setDownloadError] = useState("");

  // Debounce the typed query before it reaches the server.
  useEffect(() => {
    const timer = setTimeout(() => setDebouncedQuery(query), SEARCH_DEBOUNCE_MS);
    return () => clearTimeout(timer);
  }, [query]);

  // One search per (query, format, sort, retry). Changing any of them aborts
  // the previous request, including a load-more that was still in flight.
  useEffect(() => {
    const controller = new AbortController();
    listController.current?.abort();
    listController.current = controller;
    setList({ status: "loading", models: [], next: "", error: "" });
    setLoadingMore(false);
    setMoreError("");

    const catalogQuery: LocalCatalogQuery = {
      q: debouncedQuery.trim() || undefined,
      format,
      sort,
      limit: PAGE_SIZE,
    };
    api.listLocalCatalog(catalogQuery, controller.signal).then(
      (page) => {
        // An aborted request is superseded, not failed: drop it silently.
        if (controller.signal.aborted) return;
        setList({ status: "ready", models: page.models, next: page.next, error: "" });
      },
      (err: unknown) => {
        if (controller.signal.aborted) return;
        console.error("Models: catalog search failed", { query: catalogQuery }, err);
        setList({ status: "error", models: [], next: "", error: describeCatalogError(err) });
      },
    );
    return () => {
      listController.current?.abort();
    };
  }, [debouncedQuery, format, sort, attempt]);

  const loadMore = () => {
    if (list.status !== "ready" || !list.next || loadingMore) return;
    const controller = new AbortController();
    listController.current?.abort();
    listController.current = controller;
    setLoadingMore(true);
    setMoreError("");
    const catalogQuery: LocalCatalogQuery = {
      q: debouncedQuery.trim() || undefined,
      format,
      sort,
      limit: PAGE_SIZE,
      cursor: list.next,
    };
    api.listLocalCatalog(catalogQuery, controller.signal).then(
      (page) => {
        if (controller.signal.aborted) return;
        setList((prev) => ({ ...prev, models: [...prev.models, ...page.models], next: page.next }));
        setLoadingMore(false);
      },
      (err: unknown) => {
        if (controller.signal.aborted) return;
        console.error("Models: loading the next catalog page failed", { query: catalogQuery }, err);
        setMoreError(describeCatalogError(err));
        setLoadingMore(false);
      },
    );
  };

  const loadFiles = useCallback((repo: string) => {
    fileController.current?.abort();
    const controller = new AbortController();
    fileController.current = controller;
    setFilesState({ ...IDLE_FILES, status: "loading" });
    api.getLocalCatalogFiles(repo, controller.signal).then(
      (res) => {
        if (controller.signal.aborted) return;
        setFilesState({
          status: "ready",
          files: res.files,
          downloadsSupported: res.downloads_supported,
          memoryBytes: res.memory_bytes ?? 0,
          error: "",
        });
      },
      (err: unknown) => {
        if (controller.signal.aborted) return;
        console.error(`Models: failed to list files for ${repo} (GET /api/local/catalog/files)`, err);
        setFilesState({ ...IDLE_FILES, status: "error", error: describeCatalogError(err) });
      },
    );
  }, []);

  const loadCard = useCallback((repo: string) => {
    cardController.current?.abort();
    const controller = new AbortController();
    cardController.current = controller;
    setCardState({ ...IDLE_CARD, status: "loading" });
    api.getLocalCatalogCard(repo, controller.signal).then(
      (res) => {
        if (controller.signal.aborted) return;
        setCardState({ status: "ready", markdown: res.markdown, error: "" });
      },
      (err: unknown) => {
        if (controller.signal.aborted) return;
        console.error(`Models: failed to load the model card for ${repo} (GET /api/local/catalog/card)`, err);
        setCardState({ ...IDLE_CARD, status: "error", error: describeCatalogError(err) });
      },
    );
  }, []);

  const loadArch = useCallback((repo: string) => {
    archController.current?.abort();
    const controller = new AbortController();
    archController.current = controller;
    setArchState({ ...IDLE_ARCH, status: "loading" });
    api.getLocalCatalogArch(repo, controller.signal).then(
      (res) => {
        if (controller.signal.aborted) return;
        setArchState({ status: "ready", architecture: res.architecture, moe: res.moe, error: "" });
      },
      (err: unknown) => {
        if (controller.signal.aborted) return;
        console.error(`Models: failed to read the architecture for ${repo} (GET /api/local/catalog/arch)`, err);
        setArchState({ ...IDLE_ARCH, status: "error", error: describeCatalogError(err) });
      },
    );
  }, []);

  useEffect(
    () => () => {
      listController.current?.abort();
      fileController.current?.abort();
      cardController.current?.abort();
      archController.current?.abort();
    },
    [],
  );

  const selectRepo = (model: CatalogModel) => {
    // The combined listing mixes both formats. A repo tagged gguf reads as GGUF
    // (the downloadable path) even when it is also tagged mlx.
    const repoFormat =
      format === "gguf/mlx" ? (model.tags.includes("gguf") ? "gguf" : "mlx") : format;
    const next: SelectedRepo = { repo: model.id, format: repoFormat };
    selectedRef.current = next;
    setSelected(next);
    setDownloadError("");
    loadFiles(model.id);
    loadCard(model.id);
    loadArch(model.id);
  };

  const closeFiles = () => {
    fileController.current?.abort();
    cardController.current?.abort();
    archController.current?.abort();
    selectedRef.current = null;
    setSelected(null);
    setFilesState(IDLE_FILES);
    setCardState(IDLE_CARD);
    setArchState(IDLE_ARCH);
    setDownloadError("");
  };

  // A completed download changes the file list's `installed` flags, so refetch
  // the open repo's files. Keyed on the set of completed jobs, so selecting a
  // repo does not itself trigger a refetch.
  const doneKey = downloads.jobs
    .filter((j) => j.state === "completed")
    .map((j) => j.id)
    .join("|");
  const prevDoneKey = useRef(doneKey);
  useEffect(() => {
    if (prevDoneKey.current === doneKey) return;
    prevDoneKey.current = doneKey;
    const sel = selectedRef.current;
    if (sel) loadFiles(sel.repo);
  }, [doneKey, loadFiles]);

  const startDownload = async (file: CatalogFile) => {
    const sel = selectedRef.current;
    if (!sel) return;
    // A repo with exactly one projector sends it with the model file. Zero or
    // several: send nothing extra, and never an empty string.
    const projectors = filesState.files.filter((f) => f.mmproj);
    const onlyProjector = projectors.length === 1 ? projectors[0] : undefined;
    const req: StartLocalDownloadRequest = onlyProjector
      ? { repo: sel.repo, file: file.path, mmproj_file: onlyProjector.path }
      : { repo: sel.repo, file: file.path };
    setDownloadBusy(file.path);
    setDownloadError("");
    try {
      const res = await api.startLocalDownload(req);
      downloads.insertIfMissing(res.job);
    } catch (err) {
      console.error(`Models: failed to start download of ${sel.repo}/${file.path}`, err);
      setDownloadError(`Could not start ${file.path}: ${errorMessage(err)}`);
    } finally {
      setDownloadBusy(null);
    }
  };

  const activeDownload = (repo: string, path: string) =>
    downloads.jobs.some((j) => j.repo === repo && j.file === path && isActiveDownload(j.state));

  return (
    <section aria-label="Discover models" className="space-y-4">
      <div className="flex flex-wrap items-end gap-2">
        <div className="min-w-[14rem] flex-1">
          <Input
            type="search"
            aria-label="Search Hugging Face models"
            placeholder="Search models, for example llama"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
        </div>
        <Select value={format} onValueChange={(v) => setFormat(v as LocalCatalogFormat)}>
          <SelectTrigger aria-label="Format" className="w-32">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {FORMAT_OPTIONS.map((f) => (
              <SelectItem key={f} value={f}>
                {FORMAT_LABEL[f]}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select value={sort} onValueChange={(v) => setSort(v as LocalCatalogSort)}>
          <SelectTrigger aria-label="Sort" className="w-44">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {SORT_OPTIONS.map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      <div className="grid gap-4 md:grid-cols-2">
        <div className="min-w-0 space-y-3">
          {list.status === "loading" && (
            <p role="status" className="text-sm text-muted-foreground">
              Searching...
            </p>
          )}
          {list.status === "error" && (
            <div role="alert" className="flex flex-wrap items-center gap-3 text-sm text-destructive">
              <span>Search failed: {list.error}</span>
              <Button size="sm" variant="outline" onClick={() => setAttempt((n) => n + 1)}>
                Retry search
              </Button>
            </div>
          )}
          {list.status === "ready" && list.models.length === 0 && (
            <p className="text-sm text-muted-foreground">No models match this search.</p>
          )}
          {list.models.length > 0 && (
            <ul aria-label="Catalog results" className="divide-y rounded-md border">
              {list.models.map((m) => (
                <li key={m.id} className="space-y-1.5 p-3">
                  <div className="flex flex-wrap items-center gap-2">
                    <button
                      type="button"
                      aria-pressed={selected?.repo === m.id}
                      onClick={() => selectRepo(m)}
                      className="break-all text-left font-medium hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring rounded-sm"
                    >
                      {m.id}
                    </button>
                    {m.gated && (
                      <span className="inline-flex items-center gap-1 text-xs text-muted-foreground">
                        <Lock className="h-3 w-3" aria-hidden="true" />
                        Gated
                      </span>
                    )}
                  </div>
                  <div className="flex flex-wrap items-center gap-1.5 text-xs">
                    <TrustBadges trust={m.trust} />
                    <span className="text-muted-foreground">
                      {`${formatCount(m.downloads)} downloads`} · {`${formatCount(m.likes)} likes`}
                    </span>
                    {m.pipeline_tag && <span className="text-muted-foreground">{m.pipeline_tag}</span>}
                  </div>
                </li>
              ))}
            </ul>
          )}
          {list.status === "ready" && list.next && (
            <Button variant="outline" size="sm" onClick={loadMore} disabled={loadingMore}>
              {loadingMore ? "Loading..." : "Load more"}
            </Button>
          )}
          {moreError && (
            <p role="alert" className="text-sm text-destructive">
              Could not load more results: {moreError}
            </p>
          )}
        </div>

        {selected && (
          <FilePanel
            selected={selected}
            filesState={filesState}
            cardState={cardState}
            archState={archState}
            onRetryCard={() => loadCard(selected.repo)}
            downloadBusy={downloadBusy}
            downloadError={downloadError}
            activeDownload={activeDownload}
            onDownload={startDownload}
            onClose={closeFiles}
            onRetry={() => loadFiles(selected.repo)}
          />
        )}
      </div>
    </section>
  );
}

function TrustBadges({ trust }: { trust: LocalCatalogTrust[] }) {
  const present = TRUST_ORDER.filter((t) => trust.includes(t));
  if (present.length === 0) {
    return <span className="text-muted-foreground">Unverified publisher</span>;
  }
  return (
    <>
      {present.map((t) => (
        <Tooltip key={t}>
          <TooltipTrigger asChild>
            <Badge variant="secondary" tabIndex={0} className="cursor-help">
              {TRUST_INFO[t].label}
            </Badge>
          </TooltipTrigger>
          <TooltipContent>{TRUST_INFO[t].help}</TooltipContent>
        </Tooltip>
      ))}
    </>
  );
}

interface FilePanelProps {
  selected: SelectedRepo;
  filesState: FilesState;
  cardState: CardState;
  archState: ArchState;
  onRetryCard: () => void;
  downloadBusy: string | null;
  downloadError: string;
  activeDownload: (repo: string, path: string) => boolean;
  onDownload: (file: CatalogFile) => void;
  onClose: () => void;
  onRetry: () => void;
}

const MODEL_CARD_REMARK_PLUGINS = [remarkGfm];
// Raw HTML is parsed (rehype-raw) then stripped of anything unsafe
// (rehype-sanitize drops script/style/iframe and event handlers), so a model
// card can use benign embedded HTML without exposing the page to XSS.
const MODEL_CARD_REHYPE_PLUGINS = [rehypeRaw, rehypeSanitize];

/** The repo's model card, rendered as markdown. A repo with no card shows nothing. */
function ModelCard({ cardState, onRetry }: { cardState: CardState; onRetry: () => void }) {
  if (cardState.status === "loading") {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        Loading model card...
      </p>
    );
  }
  if (cardState.status === "error") {
    return (
      <div role="alert" className="flex flex-wrap items-center gap-3 text-sm text-destructive">
        <span>Could not load the model card: {cardState.error}</span>
        <Button size="sm" variant="outline" onClick={onRetry}>
          Retry
        </Button>
      </div>
    );
  }
  if (cardState.status !== "ready" || cardState.markdown === "") return null;
  // Raw HTML is rendered after sanitization (script/style/iframe and event
  // handlers are stripped). Links go through MarkdownLink, which asks before
  // opening anything. Images go through CardImage, which never requests the
  // remote source.
  return (
    <section aria-label="Model card" className="max-h-96 overflow-y-auto rounded-xl border bg-card p-4">
      <div className="prose prose-invert prose-sm max-w-none break-words text-sm [overflow-wrap:anywhere]">
        <ReactMarkdown
          remarkPlugins={MODEL_CARD_REMARK_PLUGINS}
          rehypePlugins={MODEL_CARD_REHYPE_PLUGINS}
          components={{ a: MarkdownLink, img: CardImage }}
        >
          {cardState.markdown}
        </ReactMarkdown>
      </div>
    </section>
  );
}

/** An image in a model card is a remote request the user did not ask for, so none is loaded. The alt text stands in for it. */
function CardImage({ alt }: { alt?: string }) {
  const label = alt?.trim() ? alt : "image";
  return <span className="italic text-muted-foreground">{label}</span>;
}

/** Under the repo title: a MoE label when the architecture is one, or a muted line when the lookup failed. Nothing otherwise. */
function ArchitectureNote({ archState }: { archState: ArchState }) {
  if (archState.status === "error") {
    return <p className="text-xs text-muted-foreground">Architecture unavailable: {archState.error}</p>;
  }
  if (archState.status !== "ready" || !archState.moe) return null;
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Badge variant="secondary" tabIndex={0} className="cursor-help">
          Mixture of experts
        </Badge>
      </TooltipTrigger>
      <TooltipContent>
        {`GGUF architecture ${archState.architecture}. All experts stay in memory, so the memory figures count every expert.`}
      </TooltipContent>
    </Tooltip>
  );
}

/** The three memory figures for one model file, in GB. Absent for non-model files. */
function memoryLine(file: CatalogFile) {
  if (file.required_bytes === undefined || file.ideal_bytes === undefined || file.ram_bytes === undefined) {
    return null;
  }
  return (
    <p className="text-xs text-muted-foreground">
      {`Required VRAM ${formatGB(file.required_bytes)} · Ideal VRAM ${formatGB(file.ideal_bytes)} · RAM needed ${formatGB(file.ram_bytes)}`}
    </p>
  );
}

function FitBadge({ fit, memoryBytes }: { fit: CatalogFit; memoryBytes: number }) {
  const info = FIT_INFO[fit];
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Badge variant={info.variant} tabIndex={0} className={cn("cursor-help", info.className)}>
          {info.label}
        </Badge>
      </TooltipTrigger>
      <TooltipContent>{`${GB_HELP_PREFIX} (${wholeGB(memoryBytes)} GB). Not a guarantee.`}</TooltipContent>
    </Tooltip>
  );
}

function FilePanel({
  selected,
  filesState,
  cardState,
  archState,
  onRetryCard,
  downloadBusy,
  downloadError,
  activeDownload,
  onDownload,
  onClose,
  onRetry,
}: FilePanelProps) {
  const readOnly = selected.format === "mlx";
  const modelFiles = filesState.files.filter((f) => !f.mmproj);
  const projectors = filesState.files.filter((f) => f.mmproj);

  const renderRow = (file: CatalogFile) => {
    const active = activeDownload(selected.repo, file.path);
    return (
      <li key={file.path} className="flex flex-wrap items-center justify-between gap-2 py-2">
        <div className="min-w-0">
          <p className="break-all font-mono text-xs">{file.path}</p>
          <p className="text-xs text-muted-foreground">{formatSize(file.size)}</p>
          {memoryLine(file)}
        </div>
        <div className="flex items-center gap-2">
          {file.fit && <FitBadge fit={file.fit} memoryBytes={filesState.memoryBytes} />}
          {file.installed && <Badge variant="secondary">Installed</Badge>}
          {!file.installed && !readOnly && !file.mmproj && file.downloadable && (
            <Button
              size="sm"
              variant="outline"
              aria-label={`Download ${file.path}`}
              disabled={!filesState.downloadsSupported || downloadBusy !== null || active}
              onClick={() => onDownload(file)}
            >
              <Download className="h-3.5 w-3.5" aria-hidden="true" />
              {active ? "Downloading..." : "Download"}
            </Button>
          )}
          {!file.installed && !readOnly && !file.mmproj && !file.downloadable && (
            <span className="text-xs text-muted-foreground">Not downloadable</span>
          )}
        </div>
      </li>
    );
  };

  return (
    <section aria-label={`Files in ${selected.repo}`} className="min-w-0 space-y-3 rounded-md border p-3">
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0 space-y-1">
          <h3 className="break-all text-sm font-semibold">{selected.repo}</h3>
          <ArchitectureNote archState={archState} />
        </div>
        <Button size="sm" variant="ghost" aria-label="Close file list" onClick={onClose}>
          Close
        </Button>
      </div>

      <ModelCard cardState={cardState} onRetry={onRetryCard} />

      {filesState.status === "loading" && (
        <p role="status" className="text-sm text-muted-foreground">
          Loading files...
        </p>
      )}
      {filesState.status === "error" && (
        <div role="alert" className="flex flex-wrap items-center gap-3 text-sm text-destructive">
          <span>Could not load files: {filesState.error}</span>
          <Button size="sm" variant="outline" onClick={onRetry}>
            Retry
          </Button>
        </div>
      )}

      {filesState.status === "ready" && (
        <>
          {readOnly && (
            <p className="rounded-md bg-muted px-3 py-2 text-sm text-muted-foreground">
              MLX downloads are not available yet. The files are listed for reference only.
            </p>
          )}
          {!filesState.downloadsSupported && (
            <p className="rounded-md bg-muted px-3 py-2 text-sm text-muted-foreground">
              Downloads are not available: local models cannot run on this platform.
            </p>
          )}
          {filesState.files.length === 0 && <p className="text-sm text-muted-foreground">This repo has no files.</p>}
          {modelFiles.length > 0 && <ul className="divide-y">{modelFiles.map(renderRow)}</ul>}
          {projectors.length > 0 && (
            <div className="space-y-1">
              <h4 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">Vision projector</h4>
              <p className="text-xs text-muted-foreground">
                Projector files are not downloaded on their own. When this repo has exactly one, it downloads with
                the model file.
              </p>
              <ul className="divide-y">
                {projectors.map((file) => (
                  <li key={file.path} className="flex flex-wrap items-center justify-between gap-2 py-2">
                    <div className="min-w-0">
                      <p className="break-all font-mono text-xs">{file.path}</p>
                      <p className="text-xs text-muted-foreground">{formatSize(file.size)}</p>
                    </div>
                    {file.installed && <Badge variant="secondary">Installed</Badge>}
                  </li>
                ))}
              </ul>
            </div>
          )}
          {downloadError && (
            <p role="alert" className="text-sm text-destructive">
              {downloadError}
            </p>
          )}
        </>
      )}
    </section>
  );
}
