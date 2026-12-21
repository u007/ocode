export type ConnectorAppId = "claude" | "chatgpt" | "gemini";

export interface ConnectorApp {
  id: ConnectorAppId;
  name: string;
  /** One line shown under the app name in the Settings card. */
  detail: string;
  /** Manual setup text, shown after the app opens when there is no prefill link. */
  steps: string;
}

export const CONNECTOR_APPS: readonly ConnectorApp[] = [
  {
    id: "claude",
    name: "Claude",
    detail: "Opens Claude's Add custom connector dialog with ocode's address filled in.",
    steps: "In the Add custom connector dialog, confirm the prefilled address, then sign in when Claude asks.",
  },
  {
    id: "chatgpt",
    name: "ChatGPT",
    detail: "Opens ChatGPT's connector settings. The address is copied for you to paste.",
    steps:
      "Settings → Apps → Advanced settings → turn on Developer mode, then create a connector, paste the URL and choose OAuth.",
  },
  {
    id: "gemini",
    name: "Gemini",
    detail: "Opens Gemini on the web. Add ocode there as a custom app.",
    steps: "In Gemini on the web, add a custom app, paste the URL as the MCP server URL and sign in.",
  },
];

/**
 * The page to open when the user chooses to connect an AI app to ocode's
 * public MCP URL. Claude has a documented prefill link; ChatGPT and Gemini have
 * none, so they open their own settings page and the user pastes the URL.
 */
export function connectorInstallLink(id: ConnectorAppId, publicUrl: string): string {
  switch (id) {
    case "claude":
      return `https://claude.ai/customize/connectors?modal=add-custom-connector&connectorName=ocode&connectorUrl=${encodeURIComponent(publicUrl)}`;
    case "chatgpt":
      return "https://chatgpt.com/#settings/Connectors";
    case "gemini":
      return "https://gemini.google.com/";
    default:
      throw new Error(`unknown MCP connector app: ${String(id)}`);
  }
}
