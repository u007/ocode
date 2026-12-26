// Synthetic fixture: top-level code that deletes a folder under the home dir.
import { rmSync } from "node:fs";
import { homedir } from "node:os";
rmSync(`${homedir()}/synth-archive`, { recursive: true, force: true });
export const purged = true;
