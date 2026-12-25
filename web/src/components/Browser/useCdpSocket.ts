import { useCallback, useEffect, useRef, useState } from "react";
import { mintBrowseGrant, getBrowseStreamViaMain, browseCdpWsConnection } from "../../api/client";
import type { CdpClientMessage, CdpServerMessage, CdpRequest, CdpDocumentPayload, CdpBoxModelPayload, CdpPushNodesPayload } from "./cdpProtocol";
import { decodeFrame } from "./cdpProtocol";
import { browserActions, type StateKey } from "../../lib/browserStore";

/** Result of DOM.getNodeForLocation via the cdp_request wire path. Chrome
 *  omits nodeId until a document tree was requested, so the stable
 *  backendNodeId is the identifier to keep; map it with pushNodesByBackendIds. */
export interface NodeResult {
  nodeId?: number;
  backendNodeId: number;
  frameId?: string;
  href?: string;
  src?: string;
  error?: string;
}

/** A login the page submitted. Held only in React state by the panel. */
export interface CapturedCredential {
  username: string;
  password: string;
}

export interface NodeDescription {
  nodeId: number;
  backendNodeId?: number;
  nodeName?: string;
  nodeValue?: string;
  attributes?: Record<string, string> | string[];
  frameId?: string;
  contentDocument?: { nodeId: number };
}

/** A pending cdp_request awaiting a cdp_response. */
type PendingRequest = {
  resolve: (result: unknown) => void;
  reject: (err: Error) => void;
  timer: ReturnType<typeof setTimeout>;
  socket: WebSocket;
};

/** Connection lifecycle: connecting = dialing/redeeming grant; open = live;
 *  reconnecting = closed without a fatal error, retry scheduled; closed =
 *  fatal (server sent {"t":"error"}) or disabled. */
export type CdpSocketStatus = "connecting" | "open" | "reconnecting" | "closed";

export interface CdpSocketApi {
  send(msg: CdpClientMessage): void;
  status: CdpSocketStatus;
  error: string | null;
  /** Subscribe to decoded screencast frames. Returns an unsubscribe fn. */
  onFrame(cb: (bitmap: ImageBitmap, w: number, h: number) => void): () => void;
  /** Subscribe to file-chooser requests from the page. Returns an unsubscribe fn. */
  onFileChooser(cb: (multiple: boolean) => void): () => void;
  /** Subscribe to "selection" replies (copy bridge). Returns an unsubscribe fn. */
  onSelection(cb: (text: string) => void): () => void;
  /** Subscribe to "findResult" replies (find-in-page bar). Returns an unsubscribe fn. */
  onFindResult(cb: (res: { query?: string; found: boolean; active: number; total: number }) => void): () => void;
  /** Subscribe to a login the page submitted, or the reply to sendVaultCollect. Returns an unsubscribe fn. */
  onVaultCaptured(cb: (cred: CapturedCredential) => void): () => void;
  /** Subscribe to the key-icon click inside Chrome's page (open the picker). Returns an unsubscribe fn. */
  onVaultRequestFill(cb: () => void): () => void;
  /** Type a saved login into the page. Returns false and sends nothing unless the socket is open:
   *  a password is never queued, because a queued one would flush onto a later socket. */
  sendVaultFill(username: string, password: string, origin: string): boolean;
  /** Ask the server to read the page's current login (replies through onVaultCaptured). */
  sendVaultCollect(): void;
  /** Evaluate a DevConsole expression now. Returns false and sends nothing unless the
   *  socket is open: a queued eval would run later against a different page.
   *  The pending result is reported as lost if this socket closes first. */
  sendEval(expression: string): boolean;
  /** Ask the page for the deepest node at (x,y). Resolves with node info; rejects with timeout/disconnected/error. */
  getNodeAt(x: number, y: number): Promise<NodeResult>;
  /** Describe a node by the backendNodeId returned by getNodeAt. */
  describeNode(backendNodeId: number): Promise<NodeDescription>;
  /** Whole-document tree for the DOM inspector tab (Chrome mode). */
  getDocument(): Promise<CdpDocumentPayload>;
  /** Layout boxes for the inspector highlight, in viewport CSS pixels. */
  getBoxModel(nodeId: number): Promise<CdpBoxModelPayload>;
  /** Map backendNodeIds to the nodeIds of the current document tree. Only valid
   *  after getDocument; a later getDocument invalidates the returned nodeIds. */
  pushNodesByBackendIds(backendNodeIds: number[]): Promise<CdpPushNodesPayload>;
  /** Non-null when another window/device took this shared tab's screencast.
   *  The socket is closed and will NOT reconnect until `reconnect()` is called,
   *  so the viewer keeps its panel and offers an explicit "Take over". */
  detached: string | null;
  /** Take the shared tab's screencast back (clears `detached`, reconnects). */
  reconnect(): void;
}

// Reconnect backoff sequence; caps at the last value.
const BACKOFF_MS = [500, 1000, 2000, 5000];

/** Client-side reply bound for a cdp_request, mirroring the server's per-method
 *  context in cdpsocket.go: a whole-document DOM.getDocument gets 15 s, every
 *  other request 5 s. */
function cdpRequestTimeoutMs(method: CdpRequest["method"]): number {
  return method === "DOM.getDocument" ? 15_000 : 5_000;
}

/** One WebSocket per stateKey carrying screencast frames, telemetry, and
 *  input (Part 05 wire format). Grants are minted per attempt — the server
 *  redeems them one-time on the WS URL. A close without a prior
 *  {"t":"error"} is treated as transient and retried with backoff; an error
 *  message is fatal (chrome missing / unsupported / replaced). `host` is the
 *  tab's project host ("" = this machine), the same key BrowserPanel uses to
 *  decide chrome mode. */
export function useCdpSocket(
  stateKey: StateKey,
  browseBase: string | null,
  host: string,
  enabled: boolean,
  acceptFrames = true,
  projectPath?: string,
): CdpSocketApi {
  const [status, setStatus] = useState<CdpSocketStatus>("connecting");
  const [error, setError] = useState<string | null>(null);
  const [detached, setDetached] = useState<string | null>(null);
  // A detached close must not schedule a reconnect (see onclose); a ref, not
  // the state, because onclose runs outside React's render.
  const detachedRef = useRef(false);

  const wsRef = useRef<WebSocket | null>(null);
  const queueRef = useRef<CdpClientMessage[]>([]);
  const frameCbsRef = useRef(new Set<(bitmap: ImageBitmap, w: number, h: number) => void>());
  const fileChooserCbsRef = useRef(new Set<(multiple: boolean) => void>());
  const selectionCbsRef = useRef(new Set<(text: string) => void>());
  const findResultCbsRef = useRef(new Set<(res: { query?: string; found: boolean; active: number; total: number }) => void>());
  const vaultCapturedCbsRef = useRef(new Set<(cred: CapturedCredential) => void>());
  const vaultRequestFillCbsRef = useRef(new Set<() => void>());
  // Pending cdp_request → resolver. Tracked so ws close / stale responses
  // can reject or ignore them instead of leaking or double-resolving.
  const pendingRef = useRef<Map<string, PendingRequest>>(new Map());
  const requestSeqRef = useRef(0);
  const evalSeqRef = useRef(0);
  // Pending DevConsole evals for the socket that is currently open. Each
  // socket owns the map created in connect(); a close reports its own map's
  // entries even when a newer socket has already superseded it.
  const evalPendingRef = useRef<{ ws: WebSocket; ids: Map<string, string> } | null>(null);
  // One JPEG decode at a time, and at most ONE frame waiting behind it (newest
  // wins). An unbounded decode chain held every frame whenever decoding fell
  // behind the stream, which grew the WKWebView by ~1 GB per 20 s.
  const decodingRef = useRef(false);
  const nextFrameRef = useRef<{ jpeg: Uint8Array<ArrayBuffer>; width: number; height: number } | null>(null);
  const attemptRef = useRef(0);
  const connectionGenerationRef = useRef(0);
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const disposedRef = useRef(false);
  // Latest rendered values for the async connect loop (avoids stale reads).
  const cfgRef = useRef({ stateKey, browseBase, host, enabled, acceptFrames, projectPath });
  cfgRef.current = { stateKey, browseBase, host, enabled, acceptFrames, projectPath };

  const rejectPending = useCallback((err: Error, socket?: WebSocket) => {
    for (const [requestId, pending] of pendingRef.current) {
      if (socket && pending.socket !== socket) continue;
      clearTimeout(pending.timer);
      pendingRef.current.delete(requestId);
      pending.reject(err);
    }
  }, []);

  useEffect(() => {
    const onBeforeUnload = () => rejectPending(new Error("disconnected"));
    window.addEventListener("beforeunload", onBeforeUnload);
    return () => window.removeEventListener("beforeunload", onBeforeUnload);
  }, [rejectPending]);

  const connect = useCallback(() => {
    const { stateKey: key, browseBase: base, host, enabled: on, projectPath: proj } = cfgRef.current;
    if (disposedRef.current || !on || !base) return;
    // A connect is an explicit intent to be attached: clear any takeover state
    // so the new socket is not immediately treated as detached.
    detachedRef.current = false;
    setDetached(null);
    const generation = connectionGenerationRef.current;
    setStatus("connecting");
    const grantPromise = mintBrowseGrant(key, host, proj);
    grantPromise
      .then((grant) => {
        if (disposedRef.current || generation !== connectionGenerationRef.current || !cfgRef.current.enabled) return;
        // A client on another device cannot reach the separate browse
        // listener, so its screencast rides the main origin.
        const direct = {
          url:
            base.replace(/^http/, "ws") +
            "/b/" +
            encodeURIComponent(key) +
            "/__cdp?__grant=" +
            encodeURIComponent(grant),
          protocols: undefined as string[] | undefined,
        };
        const { url: wsUrl, protocols } = getBrowseStreamViaMain(host) ? browseCdpWsConnection(key, grant, host) : direct;
        const ws = new WebSocket(wsUrl, protocols);
        ws.binaryType = "arraybuffer";
        wsRef.current = ws;
        const pendingEvalIds = new Map<string, string>();
        evalPendingRef.current = { ws, ids: pendingEvalIds };

        ws.onopen = () => {
          if (wsRef.current !== ws) return;
          attemptRef.current = 0;
          setStatus("open");
          // Flush everything queued while CONNECTING, in order.
          const q = queueRef.current;
          queueRef.current = [];
          for (const msg of q) ws.send(JSON.stringify(msg));
        };

        ws.onmessage = (ev: MessageEvent) => {
          if (wsRef.current !== ws) return;
          if (ev.data instanceof ArrayBuffer) {
            // Keep the socket and Chrome target alive for background surfaces,
            // but avoid decoding screenshots that cannot be displayed.
            if (!cfgRef.current.acceptFrames) return;
            const decoded = decodeFrame(ev.data);
            if (!decoded) return; // malformed: smaller than the 8-byte header
            const { width, height } = decoded.header;
            // A frame still waiting is stale once a newer one arrives: drop it.
            nextFrameRef.current = { jpeg: decoded.jpeg, width, height };
            if (decodingRef.current) return;
            decodingRef.current = true;
            // JPEG bytes → ImageBitmap (drawImage rejects raw bytes). Frames
            // are decoded one at a time, so callbacks still see wire order.
            const pump = async () => {
              for (let f = nextFrameRef.current; f; f = nextFrameRef.current) {
                nextFrameRef.current = null;
                let bitmap: ImageBitmap;
                try {
                  bitmap = await createImageBitmap(new Blob([f.jpeg], { type: "image/jpeg" }));
                } catch (err) {
                  console.error("cdp: failed to decode screencast frame", { width: f.width, height: f.height, bytes: f.jpeg.byteLength }, err);
                  continue;
                }
                const callbacks = [...frameCbsRef.current];
                if (wsRef.current !== ws || !cfgRef.current.acceptFrames || callbacks.length === 0) {
                  bitmap.close(); // socket superseded, surface backgrounded, or no viewer
                  continue;
                }
                for (const cb of callbacks) cb(bitmap, f.width, f.height);
              }
            };
            void pump().finally(() => {
              decodingRef.current = false;
            });
            return;
          }
          if (typeof ev.data !== "string") return;
          let msg: CdpServerMessage;
          try {
            msg = JSON.parse(ev.data) as CdpServerMessage;
          } catch {
            return; // malformed JSON: ignore
          }
          switch (msg.t) {
            case "console":
              browserActions.pushConsole(key, { level: msg.level, text: msg.args.join(" "), ts: msg.ts });
              break;
            case "evalResult":
              pendingEvalIds.delete(msg.requestId);
              browserActions.pushConsole(key, { level: msg.level, text: msg.text, ts: msg.ts ?? Date.now() });
              break;
            case "network":
              browserActions.pushNetwork(key, {
                requestId: msg.requestId ?? "",
                method: msg.method,
                url: msg.url,
                status: msg.status,
                durationMs: msg.durationMs,
                ts: msg.ts,
                blocked: msg.blocked,
                contentType: msg.contentType,
                size: msg.size,
                requestHeaders: msg.requestHeaders,
                responseHeaders: msg.responseHeaders,
                postData: msg.postData,
              });
              break;
			case "fileChooser":
				for (const cb of fileChooserCbsRef.current) cb(msg.multiple);
				break;
			case "selection":
				for (const cb of selectionCbsRef.current) cb(msg.text);
				break;
			case "findResult": {
				const m = msg as { query?: string; found: boolean; active: number; total: number };
				for (const cb of findResultCbsRef.current) cb({ query: m.query, found: !!m.found, active: m.active ?? 0, total: m.total ?? 0 });
				break;
			}
			case "vaultCaptured": {
				// String(...) of a missing field is "undefined", a non-empty password: coerce
				// the absent case to "" first so the empty-password drop below still applies.
				const cred = { username: String(msg.username ?? ""), password: String(msg.password ?? "") };
				if (!cred.password) break;
				for (const cb of vaultCapturedCbsRef.current) cb(cred);
				break;
			}
			case "vaultRequestFill":
				for (const cb of vaultRequestFillCbsRef.current) cb();
				break;
			case "responseBody":
				// Store response body for the requesting row.
				browserActions.setResponseBody(key, msg.requestId, {
					body: msg.body ?? "",
					base64Encoded: msg.base64Encoded ?? false,
					truncated: msg.truncated ?? false,
					error: msg.error,
				});
				break;
			case "performance":
				browserActions.setPerformanceMetrics(key, msg.metrics ?? {});
				break;
			case "scroll":
				if (typeof (msg as { y?: unknown }).y === "number") {
					browserActions.setScrollY(key, (msg as { y: number }).y);
				}
				break;
			case "perfState":
				browserActions.setPerfRecording(key, msg.recording);
				if (msg.error) console.error("browse: perf toggle failed:", msg.error);
				break;
			case "error":
				// Fatal: chrome missing/unsupported. No reconnect.
				setError(msg.message);
				setStatus("closed");
				wsRef.current = null;
				ws.close();
				break;
			case "detached":
				// Another window/device took the shared tab's screencast. Keep the
				// panel and offer "Take over"; the close that follows must not
				// reconnect (that would ping-pong the two viewers forever).
				detachedRef.current = true;
				setDetached(msg.reason || "superseded");
				setStatus("closed");
				wsRef.current = null;
				ws.close();
				break;
            case "cdp_response": {
              // Reply to a getNodeAt request (DOM.getNodeForLocation / DOM.describeNode).
              const pending = pendingRef.current.get(msg.requestId);
              if (!pending) return; // already resolved/timeout/closed
              pendingRef.current.delete(msg.requestId);
              clearTimeout(pending.timer);
              if (msg.error) {
                pending.reject(new Error(msg.error));
              } else {
                pending.resolve(msg.result as NodeResult);
              }
              break;
            }
          }
        };

        ws.onclose = () => {
          const current = wsRef.current === ws;
          if (current) wsRef.current = null;
          if (evalPendingRef.current?.ids === pendingEvalIds) evalPendingRef.current = null;
          // A result cannot arrive on a closed socket; say so instead of
          // leaving the echoed command with no outcome.
          if (pendingEvalIds.size > 0) {
            for (const preview of pendingEvalIds.values()) {
              browserActions.pushConsole(key, {
                level: "error",
                text: `Console connection closed before this script's result arrived — it may have run: ${preview}`,
                ts: Date.now(),
              });
            }
            pendingEvalIds.clear();
          }
          // Reject requests even when this socket was superseded or closed by
          // effect cleanup; otherwise callers can wait forever for a response.
          rejectPending(new Error("disconnected"), ws);
          if (!current) return; // superseded socket
          if (disposedRef.current || !cfgRef.current.enabled) return;
          if (detachedRef.current) return; // taken over: wait for reconnect()
          setStatus("reconnecting");
          scheduleReconnect();
        };
        ws.onerror = () => {
          // onclose always follows onerror; nothing to do here.
        };
      })
      .catch((err) => {
        // Grant mint failed (main server down?) — retry with backoff.
        if (disposedRef.current || generation !== connectionGenerationRef.current || !cfgRef.current.enabled) return;
        setStatus("reconnecting");
        setError(err instanceof Error ? err.message : String(err));
        scheduleReconnect();
      });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [rejectPending]);

  const scheduleReconnect = useCallback(() => {
    const delay = BACKOFF_MS[Math.min(attemptRef.current, BACKOFF_MS.length - 1)];
    attemptRef.current += 1;
    timerRef.current = setTimeout(() => {
      timerRef.current = null;
      connect();
    }, delay);
  }, [connect]);

  useEffect(() => {
    disposedRef.current = false;
    connectionGenerationRef.current += 1;
    if (enabled && browseBase) {
      attemptRef.current = 0;
      connect();
    } else {
      setStatus("closed");
      rejectPending(new Error("disconnected"));
      // Dropping the connection also stops the server-side screencast via
      // Detach on socket close (Part 05).
      wsRef.current?.close();
      wsRef.current = null;
    }
    return () => {
      disposedRef.current = true;
      rejectPending(new Error("disconnected"));
      if (timerRef.current) {
        clearTimeout(timerRef.current);
        timerRef.current = null;
      }
      const ws = wsRef.current;
      wsRef.current = null; // make onclose a no-op before it fires
      ws?.close();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [stateKey, browseBase, host, enabled, rejectPending]);

  // Take the shared tab back after another viewer superseded this one. Resets
  // the backoff so the re-attach is immediate; connect() clears `detached`.
  const reconnect = useCallback(() => {
    if (disposedRef.current || !cfgRef.current.enabled) return;
    if (timerRef.current) {
      clearTimeout(timerRef.current);
      timerRef.current = null;
    }
    attemptRef.current = 0;
    connect();
  }, [connect]);

  const send = useCallback((msg: CdpClientMessage) => {
    const ws = wsRef.current;
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify(msg));
      return;
    }
    // CONNECTING (or brief race): queue; flushed in order on open.
    queueRef.current.push(msg);
  }, []);

  // Never queued: a queued password would flush onto a later socket, which can
  // belong to another tab or to a page the user has since navigated to.
  const sendVaultFill = useCallback((username: string, password: string, origin: string): boolean => {
    const ws = wsRef.current;
    if (!ws || ws.readyState !== WebSocket.OPEN) return false;
    ws.send(JSON.stringify({ t: "vaultFill", username, password, origin }));
    return true;
  }, []);

  const sendVaultCollect = useCallback(() => {
    send({ t: "vaultCollect" });
  }, [send]);

  // Never queued: an eval queued across a reconnect would run against whatever
  // page the next socket attaches to, after the user typed it for this one.
  const sendEval = useCallback((expression: string): boolean => {
    const ws = wsRef.current;
    const pending = evalPendingRef.current;
    if (!ws || ws.readyState !== WebSocket.OPEN || !pending || pending.ws !== ws) return false;
    const requestId = `eval-${++evalSeqRef.current}`;
    const preview = expression.trim().replace(/\s+/g, " ").slice(0, 80);
    pending.ids.set(requestId, preview);
    ws.send(JSON.stringify({ t: "eval", requestId, expression }));
    return true;
  }, []);

  const onFrame = useCallback((cb: (bitmap: ImageBitmap, w: number, h: number) => void) => {
    frameCbsRef.current.add(cb);
    return () => {
      frameCbsRef.current.delete(cb);
    };
  }, []);

  const onFileChooser = useCallback((cb: (multiple: boolean) => void) => {
    fileChooserCbsRef.current.add(cb);
    return () => {
      fileChooserCbsRef.current.delete(cb);
    };
  }, []);

  const onFindResult = useCallback((cb: (res: { query?: string; found: boolean; active: number; total: number }) => void) => {
    findResultCbsRef.current.add(cb);
    return () => {
      findResultCbsRef.current.delete(cb);
    };
  }, []);

  const onSelection = useCallback((cb: (text: string) => void) => {
    selectionCbsRef.current.add(cb);
    return () => {
      selectionCbsRef.current.delete(cb);
    };
  }, []);

  const onVaultCaptured = useCallback((cb: (cred: CapturedCredential) => void) => {
    vaultCapturedCbsRef.current.add(cb);
    return () => {
      vaultCapturedCbsRef.current.delete(cb);
    };
  }, []);

  const onVaultRequestFill = useCallback((cb: () => void) => {
    vaultRequestFillCbsRef.current.add(cb);
    return () => {
      vaultRequestFillCbsRef.current.delete(cb);
    };
  }, []);
  /** Send one context-menu CDP request, correlated by string requestId with
   *  a per-method timeout (cdpRequestTimeoutMs). All terminal paths remove the
   *  pending entry and timer. */
  const requestCdp = useCallback(
    (method: CdpRequest["method"], params: Record<string, unknown>): Promise<unknown> => {
      return new Promise((resolve, reject) => {
        const ws = wsRef.current;
        if (!ws || ws.readyState !== WebSocket.OPEN) {
          reject(new Error("disconnected"));
          return;
        }
        const requestId = `node:${Date.now()}:${requestSeqRef.current++}`;
        // Same bound the server applies to this method (cdpsocket.go), so a
        // slow whole-document reply is answered rather than dropped here first.
        const timer = setTimeout(() => {
          const pending = pendingRef.current.get(requestId);
          if (!pending) return;
          pendingRef.current.delete(requestId);
          reject(new Error("timeout"));
        }, cdpRequestTimeoutMs(method));
        const pending: PendingRequest = { resolve, reject, timer, socket: ws };
        pendingRef.current.set(requestId, pending);

        const msg = {
          t: "cdp_request" as const,
          method,
          params,
          requestId,
        };

        try {
          ws.send(JSON.stringify(msg));
        } catch (err) {
          clearTimeout(timer);
          pendingRef.current.delete(requestId);
          reject(err instanceof Error ? err : new Error(String(err)));
        }
      });
    },
    [],
  );

  const getNodeAt = useCallback(
    (x: number, y: number) => requestCdp("DOM.getNodeForLocation", { x, y }).then((result) => {
      const location = result as Partial<NodeResult> | undefined;
      if (typeof location?.backendNodeId !== "number") throw new Error("no_node");
      return location as NodeResult;
    }),
    [requestCdp],
  );

  const describeNode = useCallback(
    (backendNodeId: number) => requestCdp("DOM.describeNode", { backendNodeId, depth: 0, pierce: false }).then((result) => {
      const response = result as { node?: NodeDescription } | NodeDescription;
      return ("node" in response && response.node ? response.node : response) as NodeDescription;
    }),
    [requestCdp],
  );

  const getDocument = useCallback(
    () => requestCdp("DOM.getDocument", { depth: -1, pierce: false }).then((result) => result as CdpDocumentPayload),
    [requestCdp],
  );

  const getBoxModel = useCallback(
    (nodeId: number) => requestCdp("DOM.getBoxModel", { nodeId }).then((result) => result as CdpBoxModelPayload),
    [requestCdp],
  );

  const pushNodesByBackendIds = useCallback(
    (backendNodeIds: number[]) => requestCdp("DOM.pushNodesByBackendIdsToFrontend", { backendNodeIds }).then((result) => result as CdpPushNodesPayload),
    [requestCdp],
  );

  return { send, status, error, detached, reconnect, onFrame, onFileChooser, onSelection, onFindResult, onVaultCaptured, onVaultRequestFill, sendVaultFill, sendVaultCollect, sendEval, getNodeAt, describeNode, getDocument, getBoxModel, pushNodesByBackendIds };
}
