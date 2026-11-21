import { speakableText } from "./speakable-text"

const ABBREVIATIONS =
  /(?:\b(?:Mr|Mrs|Ms|Dr|Prof|Sr|Sra|Jr|St|vs|etc|Ing)\.|\b(?:[A-Za-z]\.){2,}|\b[A-Z]\.)$/i

/** Takes accumulated model text, emitting each complete speakable sentence
 * once. A revision of already-spoken text asks the caller to flush playback. */
export class SentenceStream {
  private committed = ""

  reset() {
    this.committed = ""
  }

  update(
    text: string,
    final = false,
  ): { sentences: string[]; revised: boolean } {
    const revised = this.committed !== "" && !text.startsWith(this.committed)
    if (revised) this.reset()
    let start = this.committed.length
    let fence = ""
    let inline = 0
    let lineStart = text.lastIndexOf("\n", start - 1) + 1
    const sentences: string[] = []
    const emit = (end: number) => {
      const spoken = speakableText(text.slice(start, end))
      if (spoken) sentences.push(spoken)
      this.committed = text.slice(0, end)
      start = end
    }
    for (let i = start; i < text.length; i++) {
      const char = text[i]
      if (i > 0 && text[i - 1] === "\n") lineStart = i
      if (i - lineStart <= 3 && /^[ \t]*$/.test(text.slice(lineStart, i))) {
        if (text.startsWith("@artifact ", i)) {
          const end = text.indexOf("\n", i)
          if (end < 0) break
          i = end
          continue
        }
        const marker = text.slice(i).match(/^(`{3,}|~{3,})/)?.[0]
        if (marker) {
          if (!fence) fence = marker
          else if (marker[0] === fence[0] && marker.length >= fence.length)
            fence = ""
          i += marker.length - 1
          continue
        }
      }
      if (fence) continue
      if (char === "`") {
        const count = text.slice(i).match(/^`+/)![0].length
        inline = inline === count ? 0 : inline || count
        i += count - 1
        continue
      }
      if (inline || !/[.!?。！？]/.test(char)) continue
      if (char === ".") {
        const before = text.slice(start, i + 1)
        if (
          ABBREVIATIONS.test(before) ||
          /^\s*\d+\.$/.test(text.slice(lineStart, i + 1))
        )
          continue
        if (text[i + 1] === ".") continue
        if (
          /\d/.test(text[i - 1] ?? "") &&
          (i + 1 === text.length || /\d/.test(text[i + 1]))
        )
          continue
      }
      let end = i + 1
      while (end < text.length && /["'”’\])}*_]/.test(text[end])) end++
      // CJK punctuation does not require a following space. Latin initials,
      // decimals, URL punctuation and incomplete tokens do.
      if (/[.!?]/.test(char) && end < text.length && !/\s/.test(text[end]))
        continue
      emit(end)
      i = end - 1
    }
    if (final && start < text.length) emit(text.length)
    return { sentences, revised }
  }
}
