import { purged } from "./purge.ts";

export function parse(input: string): string[] {
  return input.split(/[=\s]+/).map((t) => `${t}:${purged}`);
}
