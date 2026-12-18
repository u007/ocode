// Renders each catalog component with the repo's own primitives (components/ui,
// Radix, Tailwind 3). @json-render/shadcn is deliberately not used.
//
// Read-only views (an inline ui_render card, a submitted ui_ask result) share this
// registry and set GenUIModeContext to readOnly, so inputs and submit-style buttons
// render disabled. open_link stays live in every mode because it only opens a URL
// after the chooser confirms.
import { createContext, useContext } from "react";
import { defineRegistry, useActions, useBoundProp } from "@json-render/react";
import { catalog } from "./catalog";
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
import { cn } from "@/lib/utils";

export interface GenUIMode {
  /** True for read-only views: inputs and submit buttons are disabled. */
  readOnly: boolean;
}

/** Default is read-only, so a missing provider can never make a view interactive. */
export const GenUIModeContext = createContext<GenUIMode>({ readOnly: true });

export function useGenUIReadOnly(): boolean {
  return useContext(GenUIModeContext).readOnly;
}

const FIELD_LABEL = "text-xs font-medium text-muted-foreground";
const FIELD_INPUT =
  "w-full rounded-md border border-input bg-background px-3 py-2 text-sm text-foreground disabled:opacity-60";

const { registry } = defineRegistry(catalog, {
  components: {
    Badge: ({ props }) => (
      <Badge variant={props.variant ?? "default"}>{props.text}</Badge>
    ),

    Button: ({ props, emit }) => {
      const readOnly = useGenUIReadOnly();
      return (
        <Button
          type="button"
          variant={props.variant ?? "default"}
          disabled={readOnly}
          onClick={() => emit("press")}
        >
          {props.label}
        </Button>
      );
    },

    Card: ({ props, children }) => (
      <div className="space-y-2 rounded-md border border-border bg-card p-3">
        {props.title && (
          <h4 className="text-sm font-semibold text-foreground">{props.title}</h4>
        )}
        {props.description && (
          <p className="text-xs text-muted-foreground">{props.description}</p>
        )}
        {children}
      </div>
    ),

    Checkbox: ({ props, bindings }) => {
      const readOnly = useGenUIReadOnly();
      const [checked, setChecked] = useBoundProp<boolean>(
        props.checked as boolean | undefined,
        bindings?.checked,
      );
      return (
        <label className="flex items-center gap-2 text-sm text-foreground">
          <input
            type="checkbox"
            className="h-4 w-4 accent-blue-500"
            checked={checked ?? false}
            disabled={readOnly}
            onChange={(e) => setChecked(e.target.checked)}
          />
          {props.label}
        </label>
      );
    },

    Divider: () => <hr className="border-border" />,

    Heading: ({ props }) => {
      const level = props.level ?? 2;
      const Tag = level === 1 ? "h1" : level === 2 ? "h2" : "h3";
      const size = level === 1 ? "text-lg" : level === 2 ? "text-base" : "text-sm";
      return <Tag className={cn(size, "font-semibold text-foreground")}>{props.text}</Tag>;
    },

    Link: ({ props }) => {
      const { execute } = useActions();
      return (
        <button
          type="button"
          className="text-left text-sm text-primary underline underline-offset-4"
          onClick={() => {
            void execute({ action: "open_link", params: { url: props.url } });
          }}
        >
          {props.label}
        </button>
      );
    },

    Select: ({ props, bindings }) => {
      const readOnly = useGenUIReadOnly();
      const [value, setValue] = useBoundProp<string>(
        props.value as string | undefined,
        bindings?.value,
      );
      return (
        <div className="space-y-1">
          {props.label && <span className={FIELD_LABEL}>{props.label}</span>}
          <Select value={value ?? ""} onValueChange={setValue} disabled={readOnly}>
            <SelectTrigger className="w-full">
              <SelectValue placeholder="Choose an option" />
            </SelectTrigger>
            <SelectContent>
              {props.options.map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      );
    },

    Stack: ({ props, children }) => (
      <div
        className={cn(
          "flex",
          props.direction === "row" ? "flex-row flex-wrap items-center" : "flex-col",
          props.gap === "sm" ? "gap-1" : props.gap === "lg" ? "gap-4" : "gap-2",
        )}
      >
        {children}
      </div>
    ),

    Text: ({ props }) => (
      <p className={props.muted ? "text-xs text-muted-foreground" : "text-sm text-foreground"}>
        {props.text}
      </p>
    ),

    TextArea: ({ props, bindings }) => {
      const readOnly = useGenUIReadOnly();
      const [value, setValue] = useBoundProp<string>(
        props.value as string | undefined,
        bindings?.value,
      );
      return (
        <div className="space-y-1">
          {props.label && <span className={FIELD_LABEL}>{props.label}</span>}
          <textarea
            className={cn(FIELD_INPUT, "min-h-20")}
            value={value ?? ""}
            placeholder={props.placeholder ?? undefined}
            disabled={readOnly}
            onChange={(e) => setValue(e.target.value)}
          />
        </div>
      );
    },

    TextField: ({ props, bindings }) => {
      const readOnly = useGenUIReadOnly();
      const [value, setValue] = useBoundProp<string>(
        props.value as string | undefined,
        bindings?.value,
      );
      return (
        <div className="space-y-1">
          {props.label && <span className={FIELD_LABEL}>{props.label}</span>}
          <Input
            value={value ?? ""}
            placeholder={props.placeholder ?? undefined}
            disabled={readOnly}
            onChange={(e) => setValue(e.target.value)}
          />
        </div>
      );
    },
  },
  // defineRegistry requires an entry for every catalog action. The real handlers
  // are supplied per view to JSONUIProvider (see GenUIView), which is the only
  // path json-render uses to run an action. These entries throw if anything ever
  // calls them through registry.handlers(), so a miswiring fails loudly.
  actions: {
    open_link: async () => {
      throw new Error("genui: open_link handler is supplied by GenUIView, not the registry");
    },
    submit: async () => {
      throw new Error("genui: submit handler is supplied by GenUIView, not the registry");
    },
  },
});

export { registry };
