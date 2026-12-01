// nyc only knows files the browser actually loaded. A lazy route that no test opens
// would silently drop out of the report and inflate the percentage, so fail on that.
import { readFileSync, readdirSync, statSync } from "node:fs";
import { join, relative, resolve } from "node:path";

const root = resolve(import.meta.dirname, "..");
const summary = JSON.parse(readFileSync(join(root, "coverage/coverage-summary.json"), "utf8"));
const reported = new Set(Object.keys(summary).filter((k) => k !== "total").map((k) => relative(root, k)));

const walk = (dir) =>
  readdirSync(dir).flatMap((f) => {
    const p = join(dir, f);
    return statSync(p).isDirectory() ? walk(p) : [relative(root, p)];
  });

// Type-only files have no runtime code and never appear in coverage
const typeOnly = new Set(["src/types/index.ts", "src/vite-env.d.ts"]);
const missing = walk(join(root, "src"))
  .filter((f) => /\.(ts|tsx)$/.test(f) && !typeOnly.has(f) && !reported.has(f));

if (missing.length) {
  console.error("Never loaded by any test (0% coverage, not in report):\n  " + missing.join("\n  "));
  process.exit(1);
}
console.log(`All ${reported.size} source files were loaded by the tests.`);
