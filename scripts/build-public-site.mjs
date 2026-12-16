import { promises as fs } from "node:fs";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const sourceSlugs = [
  "install",
  "use",
  "compitas",
  "troubleshooting",
  "cli",
  "gateway",
  "embedding",
];

function escapeHtml(value) {
  return value
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}

function slugify(value) {
  return value
    .toLowerCase()
    .replace(/<[^>]*>/g, "")
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
}

function stripInlineMarkdown(value) {
  const codeTokens = [];
  let text = protectCodeSpans(value, codeTokens).text;
  codeTokens.forEach((code, index) => {
    text = text.replaceAll(`%%CODE${index}%%`, () => code.text);
  });
  return text
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/\[([^\]]+)\]\([^)]*\)/g, "$1")
    .replace(/\*\*(.*?)\*\*/g, "$1")
    .replace(/__(.*?)__/g, "$1")
    .replace(/~~(.*?)~~/g, "$1")
    .replace(/\*([^*\n]+)\*/g, "$1")
    .replace(/(^|[^A-Za-z0-9])_([^_\n]+)_($|[^A-Za-z0-9])/g, "$1$2$3")
    .trim();
}

function protectCodeSpans(value, codeTokens) {
  let text = "";
  let i = 0;
  while (i < value.length) {
    if (value[i] !== "`") {
      text += value[i];
      i++;
      continue;
    }

    const openingStart = i;
    while (i < value.length && value[i] === "`") i++;
    const openingLength = i - openingStart;
    let closingStart = -1;
    let search = i;
    while (search < value.length) {
      if (value[search] !== "`") {
        search++;
        continue;
      }
      const runStart = search;
      while (search < value.length && value[search] === "`") search++;
      if (search - runStart === openingLength) {
        closingStart = runStart;
        break;
      }
    }

    if (closingStart < 0) {
      text += "`".repeat(openingLength);
      continue;
    }

    let code = value.slice(i, closingStart).replace(/\r\n?/g, "\n").replace(/\n/g, " ");
    if (code.startsWith(" ") && code.endsWith(" ") && code.trim()) code = code.slice(1, -1);
    const token = `%%CODE${codeTokens.length}%%`;
    codeTokens.push({
      html: `<code>${escapeHtml(code)}</code>`,
      text: code,
    });
    text += token;
    i = closingStart + openingLength;
  }
  return { text };
}

function rewriteHref(href, currentSlug, slugs) {
  const trimmed = href.trim();
  if (/^(https?:|mailto:|#)/i.test(trimmed)) return trimmed;
  const hashIndex = trimmed.indexOf("#");
  const rawPath = (hashIndex >= 0 ? trimmed.slice(0, hashIndex) : trimmed).replace(/\\/g, "/");
  const anchor = hashIndex >= 0 ? trimmed.slice(hashIndex + 1) : "";
  if (!rawPath) return anchor ? "#" + anchor : "#";

  let normalized = rawPath;
  while (normalized.startsWith("./")) normalized = normalized.slice(2);
  const parentRelative = /^(\.\.\/)+/.test(normalized);
  const withoutParents = normalized.replace(/^(\.\.\/)+/, "");

  if (!parentRelative) {
    const docsMatch = withoutParents.match(/^docs\/([^/]+)\.md$/i)
      || withoutParents.match(/^([^/]+)\.md$/i);
    if (docsMatch) {
      const target = docsMatch[1].toLowerCase();
      if (slugs.has(target)) {
        return target === currentSlug
          ? (anchor ? "#" + anchor : "#")
          : `../${target}/` + (anchor ? "#" + anchor : "");
      }
    }
  }

  if (parentRelative) {
    const rootFile = withoutParents;
    if (/\.md$/i.test(rootFile) && slugs.has(rootFile.replace(/\.md$/i, "").toLowerCase()) && !rootFile.includes("/")) {
      const target = rootFile.replace(/\.md$/i, "").toLowerCase();
      return target === currentSlug
        ? (anchor ? "#" + anchor : "#")
        : `../${target}/` + (anchor ? "#" + anchor : "");
    }
    if (rootFile) {
      return "https://github.com/kayiik/compa/blob/main/" + rootFile.replace(/^\/+/, "") + (anchor ? "#" + anchor : "");
    }
  }

  const match = normalized.match(/^([^/]+)\.md$/i);
  if (match) {
    const target = match[1].toLowerCase();
    if (slugs.has(target)) {
      return target === currentSlug
        ? (anchor ? "#" + anchor : "#")
        : `../${target}/` + (anchor ? "#" + anchor : "");
    }
  }
  if (/\.md$/i.test(normalized)) {
    return "https://github.com/kayiik/compa/blob/main/" + normalized.replace(/^\/+/, "") + (anchor ? "#" + anchor : "");
  }
  return trimmed;
}

function applyInlineEmphasis(value) {
  let text = value
    .replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>")
    .replace(/~~([^~]+)~~/g, "<del>$1</del>")
    .replace(/\*([^*]+)\*/g, "<em>$1</em>")
    .replace(/(^|[^A-Za-z0-9])_([^_\n]+)_($|[^A-Za-z0-9])/g, "$1<em>$2</em>$3")
    .replace(/(^|[^A-Za-z0-9])__([^_\n]+)__($|[^A-Za-z0-9])/g, "$1<strong>$2</strong>$3");
  return text;
}

function inlineMarkdown(value, currentSlug, slugs) {
  const codeTokens = [];
  const linkTokens = [];
  let text = value.replace(/\r\n/g, "\n").replace(/\n/g, " ");
  text = protectCodeSpans(text, codeTokens).text;

  text = text.replace(/!\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)/g, (_, alt, rawHref) => {
    const href = rewriteHref(rawHref, currentSlug, slugs);
    const token = `%%LINK${linkTokens.length}%%`;
    let renderedAlt = stripInlineMarkdown(alt);
    codeTokens.forEach((code, index) => {
      renderedAlt = renderedAlt.replaceAll(`%%CODE${index}%%`, () => code.text);
    });
    linkTokens.push(`<img src="${escapeHtml(href)}" alt="${escapeHtml(renderedAlt)}">`);
    return token;
  });

  text = text.replace(/\[([^\]]+)\]\(([^)\s]+)(?:\s+"[^"]*")?\)/g, (_, label, rawHref) => {
    const href = rewriteHref(rawHref, currentSlug, slugs);
    const external = /^https?:/i.test(href);
    const token = `%%LINK${linkTokens.length}%%`;
    let renderedLabel = escapeHtml(label);
    renderedLabel = applyInlineEmphasis(renderedLabel);
    codeTokens.forEach((code, index) => {
      renderedLabel = renderedLabel.replaceAll(`%%CODE${index}%%`, () => code.html);
    });
    linkTokens.push(`<a href="${escapeHtml(href)}"${external ? ' rel="noopener"' : ""}>${renderedLabel}</a>`);
    return token;
  });

  text = escapeHtml(text);
  text = applyInlineEmphasis(text);

  codeTokens.forEach((code, index) => {
    text = text.replaceAll(`%%CODE${index}%%`, () => code.html);
  });
  linkTokens.forEach((link, index) => {
    text = text.replaceAll(`%%LINK${index}%%`, () => link);
  });
  return text;
}

function splitTableRow(line) {
  const trimmed = line.trim();
  const core = trimmed.startsWith("|") ? trimmed.slice(1) : trimmed;
  const noTail = core.endsWith("|") ? core.slice(0, -1) : core;
  const cells = [];
  let cell = "";
  let escaped = false;
  let inCode = false;
  for (let i = 0; i < noTail.length; i++) {
    const char = noTail[i];
    if (escaped) {
      if (char === "|") cell += "|";
      else cell += "\\" + char;
      escaped = false;
      continue;
    }
    if (char === "\\") {
      escaped = true;
      continue;
    }
    if (char === "`") inCode = !inCode;
    if (char === "|" && !inCode) {
      cells.push(cell.trim());
      cell = "";
      continue;
    }
    cell += char;
  }
  if (escaped) cell += "\\";
  cells.push(cell.trim());
  return cells;
}

function isTableSeparator(line) {
  const cells = splitTableRow(line);
  return cells.length > 0 && cells.every((cell) => /^:?-{3,}:?$/.test(cell));
}

function extractTitle(markdown) {
  const match = markdown.match(/^#\s+(.+)$/m);
  return match ? stripInlineMarkdown(match[1]) : "Compa documentation";
}

function extractDescription(markdown) {
  const withoutTitle = markdown.replace(/^#\s+.+\n+/, "").trim();
  const paragraphs = withoutTitle.split(/\n{2,}/);
  const first = paragraphs.find((block) => {
    if (!block) return false;
    if (/^(?:#|[-*+]\s|\d+\.\s|```|\|)/.test(block)) return false;
    return !block.trim().endsWith(":");
  });
  return first ? stripInlineMarkdown(first).replace(/\s+/g, " ").slice(0, 180) : "Compa product documentation.";
}

function extractHeadings(markdown) {
  const headingMap = new Map();
  const headings = [];
  for (const line of markdown.split("\n")) {
    const match = line.match(/^(#{2,3})\s+(.+)$/);
    if (!match) continue;
    const level = match[1].length;
    const text = stripInlineMarkdown(match[2]);
    let id = slugify(text);
    const used = headingMap.get(id) || 0;
    if (used > 0) id = `${id}-${used + 1}`;
    headingMap.set(slugify(text), used + 1);
    headings.push({ level, text, id });
  }
  return headings;
}

function listMarker(line) {
  const match = line.match(/^(\s*)([-*+]|\d+\.)\s+(.*)$/);
  if (!match) return null;
  return {
    indent: match[1].length,
    contentIndent: match[1].length + match[2].length + 1,
    ordered: /^\d+\.$/.test(match[2]),
    text: match[3],
  };
}

function stripListIndent(lines, indent) {
  return lines.map((line) => {
    if (!line.trim()) return "";
    let remaining = indent;
    let index = 0;
    while (index < line.length && (line[index] === " " || line[index] === "\t") && remaining > 0) {
      index++;
      remaining--;
    }
    return line.slice(index);
  });
}

function renderListBlock(lines, index, currentSlug, slugs) {
  const first = listMarker(lines[index]);
  if (!first) return { html: "", next: index };

  const ordered = first.ordered;
  const baseIndent = first.indent;
  const items = [];

  let i = index;
  while (i < lines.length) {
    const marker = listMarker(lines[i]);
    if (!marker || marker.ordered !== ordered || marker.indent !== baseIndent) break;

    i++;
    const itemParts = [marker.text];
    while (i < lines.length) {
      if (!lines[i].trim()) {
        let blankCount = 0;
        while (i < lines.length && !lines[i].trim()) {
          blankCount++;
          i++;
        }
        if (i >= lines.length) break;
        const followingMarker = listMarker(lines[i]);
        const followingIndent = lines[i].match(/^(\s*)/)?.[1].length || 0;
        if (followingMarker && followingMarker.indent <= baseIndent) break;
        if (followingIndent <= baseIndent) break;
        itemParts.push(...Array(blankCount).fill(""));
        continue;
      }
      const nextMarker = listMarker(lines[i]);
      if (nextMarker && nextMarker.indent <= baseIndent) break;
      if (!nextMarker) {
        const lineIndent = lines[i].match(/^(\s*)/)?.[1].length || 0;
        if (lineIndent <= baseIndent) {
          if (
            /^#{1,6}\s/.test(lines[i])
            || /^```/.test(lines[i].trim())
            || /^>\s?/.test(lines[i])
            || /^(-{3,}|\*{3,})$/.test(lines[i].trim())
            || (i + 1 < lines.length && lines[i].includes("|") && isTableSeparator(lines[i + 1]))
            || lineIndent === baseIndent
          ) {
            break;
          }
        }
      }
      itemParts.push(lines[i]);
      i++;
    }

    const itemFirst = itemParts[0] || "";
    const itemRest = stripListIndent(itemParts.slice(1), first.contentIndent);
    const splitIndex = itemRest.findIndex((line, lineIndex) => {
      if (!line.trim()) return true;
      if (/^#{1,6}\s/.test(line.trim()) || /^```/.test(line.trim()) || /^>\s?/.test(line) || /^(-{3,}|\*{3,})$/.test(line.trim())) return true;
      if (listMarker(line) !== null) return true;
      if (line.includes("|") && itemRest[lineIndex + 1] && isTableSeparator(itemRest[lineIndex + 1])) return true;
      return false;
    });
    const hasNestedBlock = splitIndex >= 0;
    const leadingLines = hasNestedBlock ? itemRest.slice(0, splitIndex) : itemRest;
    const leadingText = [itemFirst, ...leadingLines].join(" ");
    const inlineBody = inlineMarkdown(leadingText, currentSlug, slugs);

    if (!hasNestedBlock) {
      items.push(`<li>${inlineBody}</li>`);
      continue;
    }

    const blockLines = itemRest.slice(splitIndex);
    const blockBody = blockLines.length
      ? renderMarkdown(blockLines.join("\n"), currentSlug, slugs)
      : "";
    items.push(`<li>${inlineBody}${blockBody}</li>`);
  }

  return {
    html: ordered ? `<ol>${items.join("")}</ol>` : `<ul>${items.join("")}</ul>`,
    next: i,
  };
}

export function renderMarkdown(markdown, currentSlug, slugs) {
  const lines = markdown.replace(/\r\n/g, "\n").split("\n");
  const headingCounts = new Map();
  let html = [];
  let i = 0;
  let firstHeadingRendered = false;

  while (i < lines.length) {
    const line = lines[i];
    if (!line.trim()) {
      i++;
      continue;
    }

    if (/^```/.test(line.trim())) {
      const fence = line.trim().match(/^```(\w*)/)?.[1] || "";
      const fenceIndent = line.match(/^(\s*)/)?.[1].length || 0;
      i++;
      const code = [];
      while (i < lines.length && !/^```/.test(lines[i].trim())) {
        const codeIndent = lines[i].match(/^(\s*)/)?.[1].length || 0;
        code.push(codeIndent >= fenceIndent ? lines[i].slice(fenceIndent) : lines[i]);
        i++;
      }
      i++;
      html.push(`<pre><code${fence ? ` class="language-${escapeHtml(fence)}"` : ""}>${escapeHtml(code.join("\n"))}</code></pre>`);
      continue;
    }

    const heading = line.match(/^(#{1,6})\s+(.+)$/);
    if (heading) {
      const level = heading[1].length;
      if (level === 1) {
        if (!firstHeadingRendered) {
          const text = stripInlineMarkdown(heading[2]);
          html.push(`<h1 id="${escapeHtml(slugify(text))}">${inlineMarkdown(heading[2], currentSlug, slugs)}</h1>`);
          firstHeadingRendered = true;
        }
        i++;
        continue;
      }
      const text = stripInlineMarkdown(heading[2]);
      let id = slugify(text);
      const count = headingCounts.get(id) || 0;
      if (count > 0) id = `${id}-${count + 1}`;
      headingCounts.set(slugify(text), count + 1);
      html.push(`<h${level} id="${escapeHtml(id)}">${inlineMarkdown(heading[2], currentSlug, slugs)}</h${level}>`);
      i++;
      continue;
    }

    if (i + 1 < lines.length && line.includes("|") && isTableSeparator(lines[i + 1])) {
      const headers = splitTableRow(line);
      i += 2;
      const rows = [];
      while (i < lines.length && lines[i].trim() && lines[i].includes("|")) {
        rows.push(splitTableRow(lines[i]));
        i++;
      }
      html.push("<div class=\"table-wrap\"><table>");
      html.push("<thead><tr>");
      headers.forEach((header) => html.push(`<th>${inlineMarkdown(header, currentSlug, slugs)}</th>`));
      html.push("</tr></thead><tbody>");
      rows.forEach((row) => {
        html.push("<tr>");
        row.forEach((cell) => html.push(`<td>${inlineMarkdown(cell, currentSlug, slugs)}</td>`));
        html.push("</tr>");
      });
      html.push("</tbody></table></div>");
      continue;
    }

    if (/^(-{3,}|\*{3,})$/.test(line.trim())) {
      html.push("<hr>");
      i++;
      continue;
    }

    if (/^>\s?/.test(line)) {
      const quote = [];
      while (i < lines.length && /^>\s?/.test(lines[i])) {
        quote.push(lines[i].replace(/^>\s?/, ""));
        i++;
      }
      html.push(`<blockquote>${inlineMarkdown(quote.join(" "), currentSlug, slugs)}</blockquote>`);
      continue;
    }

    if (listMarker(line)) {
      const list = renderListBlock(lines, i, currentSlug, slugs);
      html.push(list.html);
      i = list.next;
      continue;
    }

    const paragraph = [line.trim()];
    i++;
    while (i < lines.length && lines[i].trim()) {
      if (/^#{1,6}\s|^```|^[-*+]\s|^\d+\.\s|^>\s?|^(-{3,}|\*{3,})$/.test(lines[i])) break;
      if (i + 1 < lines.length && lines[i].includes("|") && isTableSeparator(lines[i + 1])) break;
      paragraph.push(lines[i].trim());
      i++;
    }
    html.push(`<p>${inlineMarkdown(paragraph.join(" "), currentSlug, slugs)}</p>`);
  }
  return html.join("\n");
}

function docsHeaderTemplate({ title, description, body, markdown, slugs, currentSlug, kind = "doc" }) {
  const slugLinks = docsNames(slugs);
  const toc = kind === "doc" ? extractHeadings(markdown).filter((h) => h.level === 2).slice(0, 10) : [];
  const docs = slugs.size
    ? slugLinks
      .map((slug) => {
        const active = slug === currentSlug ? ' class="active"' : "";
        const label = slugLabels[slug] || slug;
        return `<a${active} href="../${slug}/">${label}</a>`;
      })
      .join("")
    : "";
  const tocHtml = toc.length
    ? `<nav class="doc-toc" aria-label="On this page">${toc.map((h) => `<a href="#${escapeHtml(h.id)}">${escapeHtml(h.text)}</a>`).join("")}</nav>`
    : "";

  return `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>${escapeHtml(title)} - Compa documentation</title>
  <meta name="description" content="${escapeHtml(description)}">
  <meta name="theme-color" content="#F7F5EF">
  <link rel="icon" type="image/svg+xml" href="./compa-mark.svg">
  <link rel="stylesheet" href="../../landing.css">
  <link rel="stylesheet" href="../../docs.css">
</head>
<body class="doc-page">
  <a class="skip" href="#doc-main">Skip to content</a>
  <header class="doc-header">
    <div class="wrap doc-nav-shell">
      <a class="brand" href="../../" aria-label="Compa home"><img src="./compa-logo.svg" alt="Compa" width="340" height="100"></a>
      <nav class="doc-nav" aria-label="Primary">
        <a href="../../#how">How it works</a>
        <a href="../../#compitas">Compitas</a>
        <a class="active" href="../">Documentation</a>
        <a class="github" href="https://github.com/kayiik/compa">GitHub</a>
      </nav>
    </div>
  </header>
  <main class="wrap doc-layout" id="doc-main">
    <aside class="doc-sidebar">
      <p class="doc-sidebar-title">Documentation</p>
      ${docs}
    </aside>
    <article class="doc-content">
      <nav class="breadcrumbs" aria-label="Breadcrumb">
        <a href="../../">Compa</a><span>/</span><a href="../">Documentation</a><span>/</span><span>${escapeHtml(title)}</span>
      </nav>
      ${kind === "doc" ? tocHtml : ""}
      ${body}
    </article>
  </main>
  <footer class="doc-footer">
    <div class="wrap doc-footer-row">
      <img src="./compa-mark.svg" alt="" width="100" height="100">
      <p>Compa documentation · <a href="https://github.com/kayiik/compa">Source</a></p>
    </div>
  </footer>
</body>
</html>`;
}

const slugLabels = {
  install: "Install",
  use: "Use Compa",
  compitas: "Compitas",
  troubleshooting: "Troubleshooting",
  cli: "Command line",
  gateway: "Gateway interface",
  embedding: "Embed the runtime",
};

function docsNames(slugs) {
  return [...slugs].filter((slug) => slugLabels[slug]).sort((a, b) => {
    const order = ["install", "use", "compitas", "troubleshooting", "cli", "gateway", "embedding"];
    return order.indexOf(a) - order.indexOf(b);
  });
}

function docsIndexTemplate(slugs, titles) {
  const cards = docsNames(slugs).map((slug) =>
    `<a class="doc-index-card" href="${slug}/"><h2>${escapeHtml(slugLabels[slug])}</h2><p>${escapeHtml(titles.get(slug) || "")}</p></a>`
  ).join("\n");
  return `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Compa documentation</title>
  <meta name="description" content="Install, use and embed Compa.">
  <meta name="theme-color" content="#F7F5EF">
  <link rel="icon" type="image/svg+xml" href="../compa-mark.svg">
  <link rel="stylesheet" href="../landing.css">
  <link rel="stylesheet" href="../docs.css">
</head>
<body class="doc-page">
  <a class="skip" href="#doc-main">Skip to content</a>
  <header class="doc-header">
    <div class="wrap doc-nav-shell">
      <a class="brand" href="../" aria-label="Compa home"><img src="./compa-logo.svg" alt="Compa" width="340" height="100"></a>
      <nav class="doc-nav" aria-label="Primary">
        <a href="../#how">How it works</a>
        <a href="../#compitas">Compitas</a>
        <a class="active" href="./">Documentation</a>
        <a class="github" href="https://github.com/kayiik/compa">GitHub</a>
      </nav>
    </div>
  </header>
  <main class="wrap doc-index" id="doc-main">
    <header class="doc-index-hero">
      <p class="section-kicker">Documentation</p>
      <h1>Everything you need to run Compa.</h1>
      <p>Installation, product use, Compitas, command-line work and embedding.</p>
    </header>
    <div class="doc-index-grid">${cards}</div>
  </main>
  <footer class="doc-footer">
    <div class="wrap doc-footer-row">
      <img src="./compa-mark.svg" alt="" width="100" height="100">
      <p>Compa documentation · <a href="https://github.com/kayiik/compa">Source</a></p>
    </div>
  </footer>
</body>
</html>`;
}

export async function buildPublicSite({ rootDir = process.cwd(), outDir = null } = {}) {
  const docsDir = path.join(rootDir, "docs");
  const destination = outDir ? path.resolve(outDir) : docsDir;
  await fs.mkdir(destination, { recursive: true });

  const titleMap = new Map();
  const markdownMap = new Map();

  for (const slug of sourceSlugs) {
    const source = path.join(docsDir, `${slug}.md`);
    try {
      const markdown = await fs.readFile(source, "utf8");
      markdownMap.set(slug, markdown);
      titleMap.set(slug, extractTitle(markdown));
    } catch {
      // A source not present in this checkout is omitted from the public build.
    }
  }
  const slugs = new Set(markdownMap.keys());

  const outputDocsDir = path.join(destination, "docs");
  await fs.rm(outputDocsDir, { recursive: true, force: true });
  await fs.mkdir(outputDocsDir, { recursive: true });
  await fs.copyFile(path.join(docsDir, "compa-mark.svg"), path.join(outputDocsDir, "compa-mark.svg"));
  await fs.copyFile(path.join(docsDir, "compa-logo.svg"), path.join(outputDocsDir, "compa-logo.svg"));

  for (const slug of slugs) {
    const markdown = markdownMap.get(slug);
    if (!markdown) continue;
    const title = titleMap.get(slug);
    const description = extractDescription(markdown);
    const body = renderMarkdown(markdown, slug, slugs);
    const page = docsHeaderTemplate({
      title,
      description,
      body,
      markdown,
      slugs,
      currentSlug: slug,
      kind: "doc",
    });
    const pageDir = path.join(outputDocsDir, slug);
    await fs.mkdir(pageDir, { recursive: true });
    await fs.copyFile(path.join(docsDir, "compa-mark.svg"), path.join(pageDir, "compa-mark.svg"));
    await fs.copyFile(path.join(docsDir, "compa-logo.svg"), path.join(pageDir, "compa-logo.svg"));
    await fs.writeFile(path.join(pageDir, "index.html"), page, "utf8");
  }

  await fs.writeFile(path.join(outputDocsDir, "index.html"), docsIndexTemplate(slugs, titleMap), "utf8");

  let landing = await fs.readFile(path.join(docsDir, "landing.html"), "utf8");
  landing = landing
    .replace(/<title>[^<]*<\/title>/, "<title>Compa: personal AI assistant for your computer</title>")
    .replace(/<meta name="description" content="[^"]*">/, '<meta name="description" content="Compa is a personal AI assistant that runs on your computer and works with files, tools, voice, chat apps and Compitas.">')
    .replace(/<div class="preview-ribbon"[^>]*>.*?<\/div>\s*/s, "")
    .replace(/href="docs\/use\/"/g, 'href="docs/use/"')
    .replace(/href="docs\/compitas\/"/g, 'href="docs/compitas/"')
    .replace(/href="docs\/troubleshooting\/"/g, 'href="docs/troubleshooting/"')
    .replace(/href="docs\/embedding\/"/g, 'href="docs/embedding/"')
    .replace(/href="https:\/\/github\.com\/kayiik\/compa\/blob\/main\/docs\/use\.md"/g, 'href="docs/use/"')
    .replace(/href="https:\/\/github\.com\/kayiik\/compa\/blob\/main\/docs\/compitas\.md"/g, 'href="docs/compitas/"')
    .replace(/href="https:\/\/github\.com\/kayiik\/compa\/blob\/main\/docs\/troubleshooting\.md"/g, 'href="docs/troubleshooting/"')
    .replace(/href="https:\/\/github\.com\/kayiik\/compa\/blob\/main\/docs\/embedding\.md"/g, 'href="docs/embedding/"')
    .replace("href=\"landing-preview.css\"", "href=\"landing.css\"");

  await fs.writeFile(path.join(destination, "index.html"), landing, "utf8");

  const landingCss = await fs.readFile(path.join(docsDir, "landing.css"), "utf8");
  await fs.writeFile(path.join(destination, "landing.css"), landingCss, "utf8");

  try {
    await fs.copyFile(path.join(docsDir, "docs.css"), path.join(destination, "docs.css"));
  } catch {
    // docs.css will be added with the docs template and copied by this script.
  }

  return {
    landing: path.join(destination, "index.html"),
    docsIndex: path.join(outputDocsDir, "index.html"),
    pages: [...markdownMap.keys()].length,
  };
}

const entry = process.argv[1] ? pathToFileURL(path.resolve(process.argv[1])).href : "";
if (entry === import.meta.url) {
  const rootDir = path.resolve(fileURLToPath(import.meta.url), "..", "..");
  buildPublicSite({ rootDir }).then((result) => {
    console.log(`Built ${result.pages} documentation pages.`);
  }).catch((error) => {
    console.error(error);
    process.exit(1);
  });
}
