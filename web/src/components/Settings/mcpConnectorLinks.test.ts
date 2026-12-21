import { describe, expect, it } from "vitest";
import { CONNECTOR_APPS, connectorInstallLink, type ConnectorAppId } from "./mcpConnectorLinks";

describe("mcpConnectorLinks", () => {
  it("lists Claude, ChatGPT and Gemini in order", () => {
    expect(CONNECTOR_APPS.map((app) => [app.id, app.name])).toEqual([
      ["claude", "Claude"],
      ["chatgpt", "ChatGPT"],
      ["gemini", "Gemini"],
    ]);
    for (const app of CONNECTOR_APPS) {
      expect(app.detail.length).toBeGreaterThan(0);
      expect(app.steps.length).toBeGreaterThan(0);
    }
  });

  it("builds the Claude prefill link with the URL percent-encoded exactly", () => {
    expect(connectorInstallLink("claude", "https://hub.example.com/api/mcp/ocode/dev-1")).toBe(
      "https://claude.ai/customize/connectors?modal=add-custom-connector&connectorName=ocode&connectorUrl=https%3A%2F%2Fhub.example.com%2Fapi%2Fmcp%2Focode%2Fdev-1",
    );
  });

  it("opens the ChatGPT connector settings page", () => {
    expect(connectorInstallLink("chatgpt", "https://hub.example.com/api/mcp/ocode/dev-1")).toBe(
      "https://chatgpt.com/#settings/Connectors",
    );
  });

  it("opens the Gemini web app", () => {
    expect(connectorInstallLink("gemini", "https://hub.example.com/api/mcp/ocode/dev-1")).toBe(
      "https://gemini.google.com/",
    );
  });

  it("throws for an unknown app id", () => {
    expect(() =>
      connectorInstallLink("copilot" as ConnectorAppId, "https://hub.example.com/api/mcp/ocode/dev-1"),
    ).toThrow(/unknown MCP connector app/);
  });
});
