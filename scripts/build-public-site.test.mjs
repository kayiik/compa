import test from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, mkdir, writeFile, readFile, rm } from "node:fs/promises";
import os from "node:os";
import path from "node:path";

import { buildPublicSite } from "./build-public-site.mjs";

test("buildPublicSite creates the landing and local documentation pages", async () => {
  const root = await mkdtemp(path.join(os.tmpdir(), "compa-public-site-"));
  const docs = path.join(root, "docs");
  await mkdir(docs, { recursive: true });

  await writeFile(path.join(docs, "landing.html"), `<!doctype html>
<html><head><title>Compa public landing</title><meta name="description" content="public"><link rel="stylesheet" href="landing.css"></head><body><main><h1>A personal AI assistant that works beside you.</h1><a href="https://github.com/kayiik/compa/blob/main/docs/use.md">Use</a></main></body></html>`);
  await writeFile(path.join(docs, "landing.css"), ":root{--cobalt:#3D63D8}");
  await writeFile(path.join(docs, "compa-mark.svg"), "<svg></svg>");
  await writeFile(path.join(docs, "compa-logo.svg"), "<svg></svg>");
  await writeFile(path.join(docs, "install.md"), "# Install\n\nRun the installer.\n\n## Windows\n\n```powershell\nirm https://example.test/install.ps1 | iex\n```\n\nSee [Use Compa](use.md#chat).\n");
  await writeFile(path.join(docs, "use.md"), "# Use Compa\n\nChat with the agent.\n\n## Chat\n\nUse the workspace.\n");

  try {
    const result = await buildPublicSite({ rootDir: root });

    const index = await readFile(path.join(docs, "index.html"), "utf8");
    assert.match(index, /A personal AI assistant/);
    assert.doesNotMatch(index, /Preview only|landing-preview\.css/);
    assert.match(index, /landing\.css/);

    const docsIndex = await readFile(path.join(docs, "docs", "index.html"), "utf8");
    assert.match(docsIndex, /Compa documentation/);
    assert.match(docsIndex, /Install/);
    assert.doesNotMatch(docsIndex, /src="..\/..\/compa-mark\.svg"|src="\.\.\/\.\.\/compa-logo\.svg"/);
    assert.match(docsIndex, /src=".\/compa-mark\.svg"/);
    assert.match(docsIndex, /src=".\/compa-logo\.svg"/);

    const install = await readFile(path.join(docs, "docs", "install", "index.html"), "utf8");
    assert.match(install, /<h1 id="install">Install<\/h1>/);
    assert.match(install, /<pre><code class="language-powershell">/);
    assert.match(install, /href="..\/use\/#chat"/);

    assert.equal(result.pages, 2);
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});
