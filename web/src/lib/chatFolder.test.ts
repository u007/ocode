import { describe, expect, it } from "vitest";
import { chatFolderFor, isPathWithin } from "./chatFolder";

describe("isPathWithin", () => {
  it("accepts the root itself and folders beneath it", () => {
    expect(isPathWithin("/repo/app", "/repo/app")).toBe(true);
    expect(isPathWithin("/repo/app/src", "/repo/app")).toBe(true);
  });

  it("compares whole segments, not string prefixes", () => {
    expect(isPathWithin("/repo/apple", "/repo/app")).toBe(false);
    expect(isPathWithin("/repo/app-wt/src", "/repo/app")).toBe(false);
  });

  it("ignores trailing slashes and handles the filesystem root", () => {
    expect(isPathWithin("/repo/app/src/", "/repo/app/")).toBe(true);
    expect(isPathWithin("/anything", "/")).toBe(true);
  });

  it("is false for empty inputs", () => {
    expect(isPathWithin("", "/repo")).toBe(false);
    expect(isPathWithin("/repo", "")).toBe(false);
  });
});

describe("chatFolderFor", () => {
  it("returns undefined when the pick is the checkout root itself", () => {
    expect(chatFolderFor("/repo/app", "/repo/app")).toBeUndefined();
    expect(chatFolderFor("/repo/app/", "/repo/app")).toBeUndefined();
  });

  it("returns the normalized folder for a subfolder", () => {
    expect(chatFolderFor("/repo/app/src/", "/repo/app")).toBe("/repo/app/src");
  });
});
