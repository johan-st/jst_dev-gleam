import { readFileSync } from "node:fs";

export function fixture() {
  const file = new URL("../../../../test/fixtures/join-spans.json", import.meta.url);
  return readFileSync(file, "utf8");
}
