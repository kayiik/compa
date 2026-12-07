import type { TFunction } from "i18next"
import { toast } from "sonner"

import type { ChatAttachment } from "@/store/chat"

const CHAT_IMAGE_MIME_TYPES = [
  "image/jpeg",
  "image/png",
  "image/gif",
  "image/webp",
  "image/bmp",
] as const

const CHAT_IMAGE_MIME_TYPE_SET = new Set<string>(CHAT_IMAGE_MIME_TYPES)
const CHAT_IMAGE_EXTENSION_BY_MIME: Record<string, string> = {
  "image/jpeg": ".jpg",
  "image/png": ".png",
  "image/gif": ".gif",
  "image/webp": ".webp",
  "image/bmp": ".bmp",
}
const CHAT_IMAGE_MIME_BY_EXTENSION: Record<string, string> = {
  ".jpg": "image/jpeg",
  ".jpeg": "image/jpeg",
  ".png": "image/png",
  ".gif": "image/gif",
  ".webp": "image/webp",
  ".bmp": "image/bmp",
}

export const CHAT_IMAGE_ACCEPT = CHAT_IMAGE_MIME_TYPES.join(",")
export const CHAT_FILE_ACCEPT =
  ".jpg,.jpeg,.png,.gif,.webp,.bmp,.mp3,.ogg,.wav,.mp4,.pdf,.csv,.txt,.md,.json,.doc,.docx,.xls,.xlsx"

const MAX_CHAT_IMAGE_SIZE_BYTES = 7 * 1024 * 1024
const MAX_CHAT_IMAGE_SIZE_LABEL = "7 MB"
const MAX_CHAT_FILE_SIZE_BYTES = 20 * 1024 * 1024
const MAX_CHAT_FILE_SIZE_LABEL = "20 MB"

function readFileAsDataUrl(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => {
      if (typeof reader.result === "string") {
        resolve(reader.result)
        return
      }
      reject(new Error("Failed to read file"))
    }
    reader.onerror = () =>
      reject(reader.error || new Error("Failed to read file"))
    reader.readAsDataURL(file)
  })
}

function getFileExtension(fileName: string): string {
  const lastDotIndex = fileName.lastIndexOf(".")
  if (lastDotIndex === -1) {
    return ""
  }
  return fileName.slice(lastDotIndex).toLowerCase()
}

function getSupportedImageMimeType(file: File): string | null {
  const normalizedType = file.type.trim().toLowerCase()
  if (normalizedType && CHAT_IMAGE_MIME_TYPE_SET.has(normalizedType)) {
    return normalizedType
  }

  const extension = getFileExtension(file.name)
  return CHAT_IMAGE_MIME_BY_EXTENSION[extension] ?? null
}

function normalizeImageFileForDataUrl(file: File, filename: string): File {
  const mimeType = getSupportedImageMimeType(file)
  if (!mimeType || file.type.trim().toLowerCase() === mimeType) {
    return file
  }

  const normalizedName = file.name.trim() || filename
  return new File([file], normalizedName, { type: mimeType })
}

function getAttachmentFilename(file: File, index: number): string {
  const trimmedName = file.name.trim()
  if (trimmedName) {
    return trimmedName
  }

  const mimeType = getSupportedImageMimeType(file)
  const extension = mimeType ? CHAT_IMAGE_EXTENSION_BY_MIME[mimeType] : ".png"
  return `image-${index + 1}${extension}`
}

function getTransferItemFiles(dataTransfer: DataTransfer | null): File[] {
  if (!dataTransfer) {
    return []
  }

  const files = Array.from(dataTransfer.files)
  if (files.length > 0) {
    return files
  }

  return Array.from(dataTransfer.items)
    .filter((item) => item.kind === "file")
    .map((item) => item.getAsFile())
    .filter((file): file is File => file !== null)
}

export function hasFileTransfer(dataTransfer: DataTransfer | null): boolean {
  if (!dataTransfer) {
    return false
  }

  if (dataTransfer.files.length > 0) {
    return true
  }

  return Array.from(dataTransfer.items).some((item) => item.kind === "file")
}

export function getTransferredFiles(dataTransfer: DataTransfer | null) {
  return getTransferItemFiles(dataTransfer)
}

export async function buildChatImageAttachments(
  files: readonly File[],
  t: TFunction,
): Promise<ChatAttachment[]> {
  const nextAttachments: ChatAttachment[] = []

  for (const [index, file] of files.entries()) {
    const filename = getAttachmentFilename(file, index)

    const mimeType = getSupportedImageMimeType(file)
    if (!mimeType) {
      toast.error(
        t("chat.invalidImage", {
          name: filename,
        }),
      )
      continue
    }

    if (file.size > MAX_CHAT_IMAGE_SIZE_BYTES) {
      toast.error(
        t("chat.imageTooLarge", {
          name: filename,
          size: MAX_CHAT_IMAGE_SIZE_LABEL,
        }),
      )
      continue
    }

    try {
      const normalizedFile = normalizeImageFileForDataUrl(file, filename)
      nextAttachments.push({
        type: "image",
        filename,
        url: await readFileAsDataUrl(normalizedFile),
        contentType: mimeType,
      })
    } catch {
      toast.error(
        t("chat.imageReadFailed", {
          name: filename,
        }),
      )
    }
  }

  return nextAttachments
}

// Mirrors the server's inline media allowlist so an unsupported file is
// rejected here instead of failing the whole message.
const CHAT_ATTACHMENT_MIME_BY_EXTENSION: Record<string, string> = {
  ...CHAT_IMAGE_MIME_BY_EXTENSION,
  ".mp3": "audio/mpeg",
  ".ogg": "audio/ogg",
  ".wav": "audio/wav",
  ".mp4": "video/mp4",
  ".pdf": "application/pdf",
  ".csv": "text/csv",
  ".txt": "text/plain",
  ".md": "text/markdown",
  ".json": "application/json",
  ".doc": "application/msword",
  ".docx":
    "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
  ".xls": "application/vnd.ms-excel",
  ".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
}
const CHAT_ATTACHMENT_MIME_SET = new Set(
  Object.values(CHAT_ATTACHMENT_MIME_BY_EXTENSION),
)

function resolveAttachmentMime(file: File, filename: string): string | null {
  const mime = file.type.trim().toLowerCase()
  if (CHAT_ATTACHMENT_MIME_SET.has(mime)) return mime
  return CHAT_ATTACHMENT_MIME_BY_EXTENSION[getFileExtension(filename)] ?? null
}

export async function buildChatAttachments(
  files: readonly File[],
  t: TFunction,
): Promise<ChatAttachment[]> {
  const nextAttachments: ChatAttachment[] = []
  for (const [index, file] of files.entries()) {
    const filename = file.name.trim() || `attachment-${index + 1}`
    const mime = resolveAttachmentMime(file, filename)
    if (!mime) {
      toast.error(t("m3.invalidAttachment", { name: filename }))
      continue
    }
    const type: ChatAttachment["type"] = mime.startsWith("image/")
      ? "image"
      : mime.startsWith("audio/")
        ? "audio"
        : mime.startsWith("video/")
          ? "video"
          : "file"
    if (
      file.size >
      (type === "image" ? MAX_CHAT_IMAGE_SIZE_BYTES : MAX_CHAT_FILE_SIZE_BYTES)
    ) {
      toast.error(
        t("m3.attachmentTooLarge", {
          name: filename,
          size:
            type === "image"
              ? MAX_CHAT_IMAGE_SIZE_LABEL
              : MAX_CHAT_FILE_SIZE_LABEL,
        }),
      )
      continue
    }
    try {
      nextAttachments.push({
        type,
        filename,
        url: await readFileAsDataUrl(
          new File([file], filename, { type: mime }),
        ),
        contentType: mime,
      })
    } catch {
      toast.error(t("m3.attachmentReadFailed", { name: filename }))
    }
  }
  return nextAttachments
}
