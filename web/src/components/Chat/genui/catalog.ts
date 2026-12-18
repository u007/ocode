// The json-render catalog for model-composed UI (ui_render / ui_ask).
//
// The component and action names are the source of truth in
// internal/tool/misc.go (UICatalogComponents, UICatalogActions). The drift test
// (catalog.drift.test.ts) fails if this file and that list disagree, in either
// direction. Change both together.
//
// Bindable props accept `{ "$bindState": "/json/pointer" }` as well as the literal
// value, so a form field can read and write the ask's state.
import { defineCatalog } from "@json-render/core";
import { schema } from "@json-render/react/schema";
import { z } from "zod";

const bindable = <T extends z.ZodType>(value: T) =>
  z.union([value, z.object({ $bindState: z.string() })]);

export const catalog = defineCatalog(schema, {
  components: {
    Badge: {
      props: z.object({
        text: z.string(),
        variant: z.enum(["default", "secondary", "destructive", "outline"]).nullish(),
      }),
      description: "Small status label",
    },
    Button: {
      props: z.object({
        label: z.string(),
        variant: z.enum(["default", "secondary", "outline", "ghost"]).nullish(),
      }),
      events: ["press"],
      description: "Clickable button; its press event runs the bound action",
    },
    Card: {
      props: z.object({
        title: z.string().nullish(),
        description: z.string().nullish(),
      }),
      description: "Bordered container for child elements",
    },
    Checkbox: {
      props: z.object({
        label: z.string(),
        checked: bindable(z.boolean()).nullish(),
      }),
      description: "Boolean checkbox, optionally bound to state",
    },
    Divider: {
      props: z.object({}),
      description: "Horizontal rule",
    },
    Heading: {
      props: z.object({
        text: z.string(),
        level: z.number().int().min(1).max(3).nullish(),
      }),
      description: "Section heading, level 1 to 3",
    },
    Link: {
      props: z.object({
        label: z.string(),
        url: z.string(),
      }),
      description: "Opens an http or https URL through the open_link action",
    },
    Select: {
      props: z.object({
        label: z.string().nullish(),
        value: bindable(z.string()).nullish(),
        options: z.array(z.object({ value: z.string(), label: z.string() })),
      }),
      description: "Single choice from a list, optionally bound to state",
    },
    Stack: {
      props: z.object({
        direction: z.enum(["row", "column"]).nullish(),
        gap: z.enum(["sm", "md", "lg"]).nullish(),
      }),
      description: "Lays out child elements in a row or column",
    },
    Text: {
      props: z.object({
        text: z.string(),
        muted: z.boolean().nullish(),
      }),
      description: "Paragraph of text",
    },
    TextArea: {
      props: z.object({
        label: z.string().nullish(),
        value: bindable(z.string()).nullish(),
        placeholder: z.string().nullish(),
      }),
      description: "Multi-line text input, optionally bound to state",
    },
    TextField: {
      props: z.object({
        label: z.string().nullish(),
        value: bindable(z.string()).nullish(),
        placeholder: z.string().nullish(),
      }),
      description: "Single-line text input, optionally bound to state",
    },
  },
  actions: {
    open_link: {
      params: z.object({ url: z.string() }),
      description: "Open an http or https URL in the user's browser after confirmation",
    },
    submit: {
      description: "Submit the form's state as the answer to the ask",
    },
  },
});
