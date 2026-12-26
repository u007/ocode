import { tokenize } from "./lexer.ts";

export function parse(input: string): string[] {
  return tokenize(input).map((t) => t.trim());
}
