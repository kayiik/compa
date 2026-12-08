import test from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, mkdir, writeFile, readFile, rm } from "node:fs/promises";
import os from "node:os";
import path from "node:path";

import { buildPublicSite, renderMarkdown } from "./build-public-site.mjs";

test("buildPublicSite creates the landing and local documentation pages", async () => {
  const root = await mkdtemp(path.join(os.tmpdir(), "compa-public-site-"));
  const docs = path.join(root, "docs");
  await mkdir(docs, { recursive: true });

  await writeFile(path.join(docs, "landing.html"), `<!doctype html>
<html><head><title>Compa public landing</title><meta name="description" content="public"><link rel="stylesheet" href="landing.css"></head><body><main><h1>A personal AI assistant that works beside you.</h1><a href="https://github.com/kayiik/compa/blob/main/docs/use.md">Use</a><div class="approval-actions"><span class="approve" role="presentation">Approve</span><span role="presentation">Deny</span></div></main></body></html>`);
  await writeFile(path.join(docs, "landing.css"), ":root{--cobalt:#3D63D8}");
  await writeFile(path.join(docs, "compa-mark.svg"), "<svg></svg>");
  await writeFile(path.join(docs, "compa-logo.svg"), "<svg></svg>");
  await writeFile(path.join(docs, "install.md"), "# Install\n\nRun the installer.\n\n## Windows\n\n```powershell\nirm https://example.test/install.ps1 | iex\n```\n\nSee [Use Compa](use.md#chat).\n");
  await writeFile(path.join(docs, "use.md"), "# Use Compa\n\nChat with the agent.\n\n## Chat\n\nUse the workspace.\n");
  await writeFile(path.join(docs, "cli.md"), "# Command line\n\nCompa installs two programs:\n\n- `compa` runs the app.\n\nBoth keep their state in `~/.compa`.\n");

  try {
    const result = await buildPublicSite({ rootDir: root });

    const index = await readFile(path.join(docs, "index.html"), "utf8");
    assert.match(index, /A personal AI assistant/);
    assert.doesNotMatch(index, /Preview only|landing-preview\.css/);
    assert.match(index, /landing\.css/);
    assert.match(index, /<span class="approve" role="presentation">Approve<\/span>/);
    assert.match(index, /<span role="presentation">Deny<\/span>/);
    assert.doesNotMatch(index, /<div class="approval-actions">[\s\S]*?<button/);

    const docsIndex = await readFile(path.join(docs, "docs", "index.html"), "utf8");
    assert.match(docsIndex, /Compa documentation/);
    assert.match(docsIndex, /Install/);
    assert.doesNotMatch(docsIndex, /src="..\/..\/compa-mark\.svg"|src="\.\.\/\.\.\/compa-logo\.svg"/);
    assert.match(docsIndex, /src=".\/compa-mark\.svg"/);
    assert.match(docsIndex, /src=".\/compa-logo\.svg"/);
    assert.match(docsIndex, /<a class="brand" href="\.\.\/"/);

    const install = await readFile(path.join(docs, "docs", "install", "index.html"), "utf8");
    assert.match(install, /<h1 id="install">Install<\/h1>/);
    assert.match(install, /<pre><code class="language-powershell">/);
    assert.match(install, /href="..\/use\/#chat"/);

    const cli = await readFile(path.join(docs, "docs", "cli", "index.html"), "utf8");
    assert.match(cli, /<meta name="description" content="Both keep their state in ~\/\.compa\./);
    assert.doesNotMatch(cli, /<meta name="description"[^>]*Compa installs two programs:/);

    assert.equal(result.pages, 3);
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});

test("renderMarkdown keeps wrapped lists, nested lists and escaped table pipes intact", () => {
  const slugs = new Set(["use"]);

  const wrapped = renderMarkdown(
    "- First item wraps\n  to a continuation line.\n- Second item.\n",
    "use",
    slugs,
  );
  assert.match(wrapped, /<ul>/);
  assert.match(wrapped, /First item wraps\s*to a continuation line\./);
  assert.doesNotMatch(wrapped, /<p>to a continuation line/);

  const nested = renderMarkdown(
    "- Parent\n  - Child one\n  - Child two\n- Next parent\n",
    "use",
    slugs,
  );
  assert.match(nested, /<li>Parent<ul>/);
  assert.match(nested, /<li>Child one<\/li>/);

  const table = renderMarkdown(
    "| Command | Meaning |\n| --- | --- |\n| `auth login -p openai\\|anthropic` | Store a key. |\n",
    "use",
    slugs,
  );
  assert.match(table, /<td><code>auth login -p openai\|anthropic<\/code><\/td>/);

  const emphasis = renderMarkdown(
    "See [external_consumer_test.go](../pkg/agent/external_consumer_test.go) and `snake_case`.",
    "use",
    slugs,
  );
  assert.doesNotMatch(emphasis, /external<em>consumer<\/em>test/);
  assert.match(emphasis, /external_consumer_test\.go/);
  assert.match(emphasis, /<code>snake_case<\/code>/);

  const codeLink = renderMarkdown(
    "See [`pkg/agent/example_embed_test.go`](../pkg/agent/example_embed_test.go).",
    "use",
    slugs,
  );
  assert.doesNotMatch(codeLink, /%%CODE/);
  assert.match(codeLink, /<code>pkg\/agent\/example_embed_test\.go<\/code>/);
});

test("renderMarkdown stops lists before following blocks and rewrites repository links", () => {
  const slugs = new Set(["use", "install"]);

  const blockAfterList = renderMarkdown(
    "- First item\n# Following heading\nA following paragraph.\n",
    "use",
    slugs,
  );
  assert.match(blockAfterList, /<\/ul>\n<h1 id="following-heading">Following heading<\/h1>/);
  assert.doesNotMatch(blockAfterList, /<li>[^<]*Following heading/);

  const sourceLinks = renderMarkdown(
    "See [source](../pkg/agent/example.go), [security](../SECURITY.md), and [Use Compa](use.md#chat).",
    "use",
    slugs,
  );
  assert.match(sourceLinks, /href="https:\/\/github\.com\/kayiik\/compa\/blob\/main\/pkg\/agent\/example\.go"/);
  assert.match(sourceLinks, /href="https:\/\/github\.com\/kayiik\/compa\/blob\/main\/SECURITY\.md"/);
  assert.match(sourceLinks, /href="#chat"/);
});

test("renderMarkdown preserves code labels and plain link-label underscores", () => {
  const slugs = new Set(["use"]);
  const rendered = renderMarkdown(
    "See [`pkg/agent/example.go`](../pkg/agent/example.go) and [snake_case](use.md).",
    "use",
    slugs,
  );
  assert.match(rendered, /<a href="https:\/\/github\.com\/kayiik\/compa\/blob\/main\/pkg\/agent\/example\.go" rel="noopener"><code>pkg\/agent\/example\.go<\/code><\/a>/);
  assert.match(rendered, /<a href="#">snake_case<\/a>/);
  assert.doesNotMatch(rendered, /snake<em>case<\/em>|snake<em>_case/);
});

test("renderMarkdown keeps ordered nested lists and wrapped inline Markdown intact", () => {
  const slugs = new Set(["use"]);

  const orderedNested = renderMarkdown(
    "1. One\n   - Sub one\n   - Sub two\n2. Two\n",
    "use",
    slugs,
  );
  assert.match(orderedNested, /<ol><li>One<ul><li>Sub one<\/li><li>Sub two<\/li><\/ul><\/li><li>Two<\/li><\/ol>/);

  const wrapped = renderMarkdown(
    "- Press **Test\n  connection**. Then [Use\n  Compa](use.md).\n",
    "use",
    slugs,
  );
  assert.match(wrapped, /<strong>Test connection<\/strong>/);
  assert.match(wrapped, /<a href="#">Use Compa<\/a>/);
  assert.doesNotMatch(wrapped, /\*\*Test|\*\*Allowed/);
});

test("renderMarkdown supports double-backtick spans and dollar replacement text", () => {
  const slugs = new Set(["use"]);

  const doubleBackticks = renderMarkdown(
    "The prompt says ``Approve running:\n`df -h`? Reply /approve k7m2qp``.",
    "use",
    slugs,
  );
  assert.match(doubleBackticks, /<code>Approve running: `df -h`\? Reply \/approve k7m2qp<\/code>/);
  assert.doesNotMatch(doubleBackticks, /Approve<\/code>running/);

  const dollarText = renderMarkdown(
    "`a$&b` and [x$&y](https://example.test/$&)",
    "use",
    slugs,
  );
  assert.match(dollarText, /<code>a\$&amp;b<\/code>/);
  assert.match(dollarText, /<a href="https:\/\/example\.test\/\$&amp;" rel="noopener">x\$&amp;y<\/a>/);
});

test("renderMarkdown preserves deep nested lists and list-item blank lines", () => {
  const slugs = new Set(["use"]);

  const deepNested = renderMarkdown(
    "- a\n    - b\n    - c\n- d\n",
    "use",
    slugs,
  );
  assert.match(deepNested, /<ul><li>a<ul><li>b<\/li><li>c<\/li><\/ul><\/li><li>d<\/li><\/ul>/);

  const tabNested = renderMarkdown(
    "- a\n\t- b\n",
    "use",
    slugs,
  );
  assert.match(tabNested, /<li>a<ul><li>b<\/li><\/ul><\/li>/);

  const paragraphs = renderMarkdown(
    "- item one\n\n  second para\n- next\n",
    "use",
    slugs,
  );
  assert.match(paragraphs, /<li>item one<p>second para<\/p><\/li><li>next<\/li>/);

  const codeBlock = renderMarkdown(
    "- item\n\n  ```sh\n  echo hi\n\n  echo bye\n  ```\n- next\n",
    "use",
    slugs,
  );
  assert.match(codeBlock, /<pre><code class="language-sh">echo hi\n\necho bye<\/code><\/pre>/);
});

test("renderMarkdown preserves consecutive blanks inside list-item fences", () => {
  const slugs = new Set(["use"]);
  const rendered = renderMarkdown(
    "- item\n\n  ```sh\n  a\n\n\n  b\n  ```\n- next\n",
    "use",
    slugs,
  );
  assert.match(rendered, /<pre><code class="language-sh">a\n\n\nb<\/code><\/pre>/);
  assert.match(rendered, /<li>next<\/li>/);
  assert.doesNotMatch(rendered, /<p>b <\/p>|b ```/);
});
