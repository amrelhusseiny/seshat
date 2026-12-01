import { readdir, readFile, stat, writeFile } from "node:fs/promises";
import { extname, resolve } from "node:path";
import { brotliCompressSync, constants } from "node:zlib";

const COMPRESSIBLE = new Set([".css", ".html", ".js", ".json", ".mjs", ".svg", ".txt", ".webmanifest", ".xml"]);
const MIN_SIZE = 1024;

/**
 * Writes a `.br` sibling for every text asset. The frontend serves the
 * precompressed bytes when the browser accepts Brotli, which is about 15%
 * smaller than gzip for the same files, and costs no CPU at request time.
 */
export default function brotliAssets() {
  let outDir;
  return {
    name: "seshat-brotli-assets",
    apply: "build",
    configResolved(config) {
      outDir = resolve(config.root, config.build.outDir);
    },
    async closeBundle() {
      const entries = await readdir(outDir, { recursive: true });
      await Promise.all(
        entries.map(async (entry) => {
          const file = resolve(outDir, entry);
          if (!COMPRESSIBLE.has(extname(file).toLowerCase())) return;
          const info = await stat(file).catch(() => undefined);
          if (!info?.isFile() || info.size < MIN_SIZE) return;
          const content = await readFile(file);
          await writeFile(`${file}.br`, brotliCompressSync(content, { params: { [constants.BROTLI_PARAM_QUALITY]: 11 } }));
        }),
      );
    },
  };
}
