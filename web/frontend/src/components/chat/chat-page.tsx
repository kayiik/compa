import {
  IconAdjustmentsHorizontal,
  IconDownload,
  IconGitBranch,
  IconPhoneCall,
  IconPlus,
  IconRefresh,
} from "@tabler/icons-react"
import { CatchBoundary, Link } from "@tanstack/react-router"
import { useAtom } from "jotai"
import {
  type ChangeEvent,
  type ClipboardEvent,
  type DragEvent,
  memo,
  useEffect,
  useEffectEvent,
  useRef,
  useState,
} from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"

import { type CompitaView, getComputeState } from "@/api/compute"
import { type SessionSummary, getSessionHistory } from "@/api/sessions"
import { ApprovalCard } from "@/components/chat/approval-card"
import { AssistantMessage } from "@/components/chat/assistant-message"
import { CallNotice } from "@/components/chat/call-notice"
import { CallPanel } from "@/components/chat/call-panel"
import { CallRecordItem } from "@/components/chat/call-record"
import {
  ChatComposer,
  type ChatInputDisabledReason,
} from "@/components/chat/chat-composer"
import { ChatEmptyState } from "@/components/chat/chat-empty-state"
import { ModelSelector } from "@/components/chat/model-selector"
import { ModuleSelector, NO_MODULE } from "@/components/chat/module-selector"
import { QuestionCard } from "@/components/chat/question-card"
import { SessionHistoryMenu } from "@/components/chat/session-history-menu"
import { tryFreeModels } from "@/components/chat/try-free-models"
import { TypingIndicator } from "@/components/chat/typing-indicator"
import { UserMessage } from "@/components/chat/user-message"
import { VoiceMessageRecorder } from "@/components/chat/voice-message-recorder"
import { PageHeader } from "@/components/page-header"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip"
import { appendCallRecord, appendCallRequest } from "@/features/call/chat-sync"
import {
  shouldOfferHandsFree,
  shouldStartHandsFree,
} from "@/features/call/fallback"
import { useCall } from "@/features/call/use-call"
import { stopChatSession } from "@/features/chat/controller"
import { finishedReply } from "@/features/chat/finished-reply"
import {
  CHAT_FILE_ACCEPT,
  buildChatAttachments,
  getTransferredFiles,
  hasFileTransfer,
} from "@/features/chat/image-input"
import {
  type ChatModelAvailability,
  resolveChatModelAvailability,
} from "@/features/chat/model-availability"
import { HandsFreeStopError } from "@/features/voice/hands-free"
import { speakableText } from "@/features/voice/speakable-text"
import { useHandsFree } from "@/features/voice/use-hands-free"
import { useVoicePlayer } from "@/features/voice/use-voice-player"
import { useVoiceRecording } from "@/features/voice/use-voice-recording"
import {
  type CallConfig,
  NoSpeechError,
  type VoiceCapabilities,
  type VoiceMode,
  callConfig,
  fetchVoiceConfig,
  voiceCapabilities,
} from "@/features/voice/voice-client"
import { useChatSelections } from "@/hooks/use-chat-selections"
import { useDefaultModel } from "@/hooks/use-default-model"
import { useGateway } from "@/hooks/use-gateway"
import { useSessionHistory } from "@/hooks/use-session-history"
import { useWebChat } from "@/hooks/use-web-chat"
import { formatModelLabel, selectionLabel } from "@/lib/model-labels"
import type { AssistantDetailVisibility } from "@/store/chat"
import type { ConnectionState } from "@/store/chat"
import type { ChatAttachment, ChatMessage } from "@/store/chat"
import {
  assistantDetailVisibilityAtom,
  clearFailedDraft,
  shouldShowAssistantMessage,
  temporaryChatAtom,
} from "@/store/chat"
import type { GatewayState } from "@/store/gateway"

const NO_VOICE: VoiceCapabilities = { dictation: false, spokenReplies: false }

// Transcripts some models return for audio without speech.
const NON_SPEECH_TRANSCRIPT = /^[[(].*[\])]$/

// How long a finished reply must stay unchanged before it is spoken: the
// server may stop typing just before the last chunk or placeholder edit.
const REPLY_SETTLE_MS = 400

/**
 * One message of the transcript. Memoized so a streamed chunk re-renders
 * only the message it changes, and fenced so a message that cannot render
 * breaks only itself, not the page with its New Chat and History buttons.
 */
const ChatMessageItem = memo(function ChatMessageItem({
  message,
  modelName,
}: {
  message: ChatMessage
  modelName?: string
}) {
  return (
    <div className="flex w-full min-w-0">
      <CatchBoundary
        getResetKey={() => message.content}
        onCatch={(error) =>
          console.error("Failed to render a chat message:", error)
        }
      >
        {message.call ? (
          <CallRecordItem record={message.call} />
        ) : message.role === "assistant" ? (
          <AssistantMessage
            content={message.content}
            attachments={message.attachments}
            kind={message.kind}
            modelName={modelName}
            modelTarget={message.modelName}
            toolCalls={message.toolCalls}
            timestamp={message.timestamp}
          />
        ) : (
          <UserMessage
            content={message.content}
            origin={message.origin}
            attachments={message.attachments}
            timestamp={message.timestamp}
            voice={message.voice}
          />
        )}
      </CatchBoundary>
    </div>
  )
})

function resolveChatInputDisabledReason({
  modelAvailability,
  connectionState,
  gatewayState,
}: {
  modelAvailability: ChatModelAvailability
  connectionState: ConnectionState
  gatewayState: GatewayState
}): ChatInputDisabledReason | null {
  if (gatewayState === "unknown") {
    return "gatewayUnknown"
  }

  if (gatewayState === "starting") {
    return "gatewayStarting"
  }

  if (gatewayState === "restarting") {
    return "gatewayRestarting"
  }

  if (gatewayState === "stopping") {
    return "gatewayStopping"
  }

  if (gatewayState === "stopped") {
    return "gatewayStopped"
  }

  if (gatewayState === "error") {
    return "gatewayError"
  }

  if (connectionState === "connecting") {
    return "websocketConnecting"
  }

  if (connectionState === "error") {
    return "websocketError"
  }

  if (connectionState === "disconnected") {
    return "websocketDisconnected"
  }

  // Only a chat with nothing to send with is blocked: without a default
  // model the chat can still pick a target or route in the selector.
  switch (modelAvailability) {
    case "loading":
      return "modelLoading"
    case "loadFailed":
      return "modelLoadError"
    case "invalid":
      return "invalidSelection"
    case "unavailable":
      return "noModelAvailable"
    default:
      return null
  }
}

export function ChatPage() {
  const { t } = useTranslation()
  const scrollRef = useRef<HTMLDivElement>(null)
  const fileInputRef = useRef<HTMLInputElement>(null)
  const [quickCaptureKey, setQuickCaptureKey] = useState(() => {
    if (typeof window === "undefined") return 0
    return new URLSearchParams(window.location.search).get("quick_capture") ===
      "1"
      ? 1
      : 0
  })
  const dragDepthRef = useRef(0)
  const [isAtBottom, setIsAtBottom] = useState(true)
  const [hasScrolled, setHasScrolled] = useState(false)
  // The module the user has pointed the agent at for this conversation. Empty
  // means none: an installed module costs one line of capability summary until
  // it is selected, and only then does its overlay and skills load.
  const [selectedModule, setSelectedModule] = useState("")
  const [input, setInput] = useState("")
  const [attachments, setAttachments] = useState<ChatAttachment[]>([])
  const [isDragActive, setIsDragActive] = useState(false)
  const [temporaryChat, setTemporaryChat] = useAtom(temporaryChatAtom)
  const [searchOpen, setSearchOpen] = useState(false)
  const [searchQuery, setSearchQuery] = useState("")
  const [searchResults, setSearchResults] = useState<
    Array<{ session: SessionSummary; matched: string }>
  >([])
  const [compitas, setCompitas] = useState<CompitaView[]>([])
  const [assistantDetailVisibility, setAssistantDetailVisibility] = useAtom(
    assistantDetailVisibilityAtom,
  )

  useEffect(() => {
    const params = new URLSearchParams(window.location.search)
    if (params.get("quick_capture") === "1") {
      params.delete("quick_capture")
      const query = params.toString()
      window.history.replaceState(
        null,
        "",
        `${window.location.pathname}${query ? `?${query}` : ""}${window.location.hash}`,
      )
    }
    const handleQuickCapture = () => {
      setQuickCaptureKey((current) => current + 1)
    }
    window.addEventListener("compa:quick-capture", handleQuickCapture)
    return () =>
      window.removeEventListener("compa:quick-capture", handleQuickCapture)
  }, [])

  const assistantDetailVisibilityOptions: Array<{
    value: AssistantDetailVisibility
    label: string
  }> = [
    { value: "none", label: t("chat.assistantDetailVisibility.none") },
    { value: "thought", label: t("chat.assistantDetailVisibility.thought") },
    {
      value: "tool_calls",
      label: t("chat.assistantDetailVisibility.toolCalls"),
    },
    { value: "all", label: t("chat.assistantDetailVisibility.all") },
  ]

  const {
    messages,
    connectionState,
    isTyping,
    isTurnActive,
    activeSessionId,
    contextUsage,
    failedDraft,
    questions,
    answerQuestion,
    cancelQuestion,
    approvals,
    answerApproval,
    sendMessage,
    sendVoiceMessage,
    selection,
    setSelection,
    switchSession,
    newChat,
  } = useWebChat()

  // A message the server refused comes back to the composer instead of being
  // lost; text typed since stays after it.
  useEffect(() => {
    if (!failedDraft) return
    setInput((current) =>
      current.trim()
        ? `${failedDraft.content}\n${current}`
        : failedDraft.content,
    )
    const restoredAttachments = failedDraft.attachments ?? []
    if (restoredAttachments.length > 0) {
      setAttachments((current) => [...restoredAttachments, ...current])
    }
    clearFailedDraft()
  }, [failedDraft])

  const { state: gwState } = useGateway()
  const {
    targets: selectionTargets,
    routes: selectionRoutes,
    loading: selectionsLoading,
    error: selectionsError,
    refresh: refreshSelections,
  } = useChatSelections()

  const defaultModel = useDefaultModel()
  // Null while the default is unknown: not loaded yet, or its load failed.
  const defaultSelection = defaultModel.loaded ? defaultModel.selection : null
  const modelsLoading = selectionsLoading || defaultModel.loading
  const modelAvailability = resolveChatModelAvailability({
    loading: modelsLoading,
    defaultSelection: defaultModel.selection,
    defaultFailed: !defaultModel.loaded && defaultModel.error !== "",
    targets: selectionTargets,
    routes: selectionRoutes,
    selectionsFailed: selectionsError !== "",
    selection,
  })
  const modelLoadError = [selectionsError, defaultModel.error]
    .filter(Boolean)
    .join("; ")
  const retryModelLoad = () =>
    void Promise.all([refreshSelections(), defaultModel.refresh()])
  const [tryingFree, setTryingFree] = useState(false)
  const handleTryFree = async () => {
    setTryingFree(true)
    try {
      if (await tryFreeModels(t)) retryModelLoad()
    } finally {
      setTryingFree(false)
    }
  }
  const inputDisabledReason = resolveChatInputDisabledReason({
    modelAvailability,
    connectionState,
    gatewayState: gwState,
  })
  const canInput = inputDisabledReason === null

  const {
    sessions,
    hasMore,
    loadError,
    loadErrorMessage,
    observerRef,
    loadSessions,
    handleDeleteSession,
  } = useSessionHistory({
    activeSessionId,
    onDeletedActiveSession: () => {
      handsFree.end()
      newChat()
    },
  })

  const syncScrollState = (element: HTMLDivElement) => {
    const { clientHeight, scrollHeight, scrollTop } = element
    setHasScrolled(scrollTop > 0)
    setIsAtBottom(scrollHeight - scrollTop <= clientHeight + 10)
  }

  const handleScroll = (e: React.UIEvent<HTMLDivElement>) => {
    syncScrollState(e.currentTarget)
  }

  useEffect(() => {
    if (scrollRef.current) {
      if (isAtBottom) {
        scrollRef.current.scrollTop = scrollRef.current.scrollHeight
      }
      syncScrollState(scrollRef.current)
    }
    // Cards change neither messages nor isTyping: follow questions and
    // approvals too, so a card that appears below the viewport scrolls into
    // view unless the owner scrolled up.
  }, [messages, isTyping, isAtBottom, questions, approvals])

  const [voiceMode, setVoiceMode] = useState<VoiceMode>("push_to_talk")
  const [calls, setCalls] = useState<CallConfig>(() => callConfig())
  const [voice, setVoice] = useState<VoiceCapabilities>(NO_VOICE)
  const [isAutoSpeak, setIsAutoSpeak] = useState(false)
  const [isVoiceMessageRecording, setIsVoiceMessageRecording] = useState(false)
  const [moduleCount, setModuleCount] = useState(0)
  // A turn ran since the last reply was spoken, so the next finished reply
  // answers it. Replies loaded from history are never spoken.
  const replyExpectedRef = useRef(false)
  // What a hands-free turn sends with. A turn outlives the render it started
  // in, so it reads the current model and module here rather than the ones
  // it closed over.
  const turnContextRef = useRef({
    selection,
    selectedModule,
    temporaryChat,
  })
  useEffect(() => {
    turnContextRef.current = {
      selection,
      selectedModule,
      temporaryChat,
    }
  }, [selection, selectedModule, temporaryChat])
  // Hands-free listens and answers aloud, so it needs both directions.
  const canHandsFree = voice.dictation && voice.spokenReplies
  const activeVoiceMode = canHandsFree ? voiceMode : "push_to_talk"

  const {
    isRecording,
    isTranscribing,
    recordingSeconds,
    volume,
    startRecording,
    stopRecording,
    cancelRecording,
  } = useVoiceRecording()

  const { speakText, stopSpeaking, isPlaying, prepareMeter, playbackLevel } =
    useVoicePlayer()
  const handsFree = useHandsFree({
    sessionId: activeSessionId,
    messages,
    turnActive: isTurnActive,
    send: async (text, sessionId, signal) => {
      const {
        selection: turnSelection,
        selectedModule: turnModule,
        temporaryChat: turnTemporaryChat,
      } = turnContextRef.current
      const sent = await sendVoiceMessage(
        {
          content: text,
          voiceText: true,
          selection: turnSelection,
          module: turnModule,
          temporary: turnTemporaryChat,
          sessionId,
        },
        5000,
        signal,
      )
      if (!sent && !signal.aborted && sessionId === activeSessionId)
        setInput((previous) => [previous, text].filter(Boolean).join("\n"))
      return sent
    },
    stopTask: stopChatSession,
    speak: speakText,
    playbackLevel,
    onError: (cause) => {
      console.error("Hands-free voice failed:", cause)
      toast.error(
        t(
          cause instanceof HandsFreeStopError
            ? "chat.voice.stopFailed"
            : "chat.voice.handsFreeFailed",
        ),
      )
    },
  })
  const isHandsFree = handsFree.active
  const liveStatus = handsFree.status
  const call = useCall({
    sessionId: activeSessionId,
    selection,
    module: selectedModule,
    language: calls.language,
    fallback: calls.fallback,
    onTask: appendCallRequest,
    onEnded: (sessionId, state) => {
      if (sessionId !== activeSessionId) return
      appendCallRecord(sessionId, state)
      if (state.ended?.record_failed) toast.error(t("call.record.saveFailed"))
      replyExpectedRef.current = false
      if (
        shouldStartHandsFree(
          sessionId,
          activeSessionId,
          state,
          canHandsFree,
          gwState === "running",
        )
      ) {
        toast.info(t("call.fallbackStarted"))
        void prepareMeter().catch(playbackFailed)
        void handsFree.start(false)
      }
    },
  })
  const startCall = () => {
    if (!canInput || call.active) return
    replyExpectedRef.current = false
    handsFree.end(false)
    cancelRecording()
    stopSpeaking()
    void call.start()
  }

  useEffect(() => {
    void fetchVoiceConfig()
      .then((config) => {
        setVoice(voiceCapabilities(config))
        setVoiceMode(config.mode || "push_to_talk")
        setIsAutoSpeak(config.speak_replies !== false)
        setCalls(callConfig(config.call))
      })
      .catch(() => setVoice(NO_VOICE))
  }, [])

  useEffect(() => {
    if (isTurnActive) replyExpectedRef.current = true
  }, [isTurnActive])

  // Another conversation's last answer is history, not a reply to speak.
  useEffect(() => {
    replyExpectedRef.current = false
  }, [activeSessionId])

  const handleToggleRecord = async () => {
    if (!canInput && !isRecording) return
    if (isRecording) {
      try {
        const cleaned = ((await stopRecording()) || "").trim()
        if (!cleaned || NON_SPEECH_TRANSCRIPT.test(cleaned)) {
          toast.info(t("chat.voice.noSpeech"))
          return
        }

        // Dictation is editable text. Only the separate recording control
        // sends audio, and only after the owner presses Send recording.
        setInput((previous) =>
          [previous.trim(), cleaned].filter(Boolean).join(" "),
        )
      } catch (err: unknown) {
        // Nothing was said: there is no message to send.
        if (err instanceof NoSpeechError) {
          toast.info(t("chat.voice.noSpeech"))
          return
        }
        toast.error(
          t("chat.voice.error", {
            error:
              err instanceof Error && err.message
                ? err.message
                : t("chat.voice.processFailed"),
          }),
        )
      }
    } else {
      try {
        stopSpeaking()
        await startRecording()
      } catch (err: unknown) {
        console.error("Failed to start the microphone:", err)
        toast.error(t("chat.voice.microphoneFailed"))
      }
    }
  }

  const handleToggleLive = () => {
    replyExpectedRef.current = false
    if (isHandsFree) {
      handsFree.end()
      stopSpeaking()
      return
    }
    if (!canInput) {
      toast.error(t("chat.voice.unavailable"))
      return
    }
    stopSpeaking()
    void prepareMeter().catch(playbackFailed)
    void handsFree.start()
  }

  const canAutoSpeak =
    isAutoSpeak &&
    voice.spokenReplies &&
    activeVoiceMode === "push_to_talk" &&
    !isHandsFree &&
    !isRecording &&
    !isVoiceMessageRecording &&
    !call.active

  const playbackFailed = (cause: unknown) => {
    console.error("Failed to play the reply:", cause)
    toast.error(t("chat.voice.playbackFailed"))
  }

  // Speaks a reply once it is complete: a streamed reply grows until its turn
  // ends. Hands-free has its own sentence stream and persistent microphone.
  const onReplyFinished = useEffectEvent((content: string) => {
    const text = speakableText(content)
    if (!replyExpectedRef.current) return
    replyExpectedRef.current = false
    if (canAutoSpeak && text) void speakText(text).catch(playbackFailed)
  })

  const reply = finishedReply(messages, isTurnActive)
  const replyId = reply?.id ?? ""
  const replyContent = reply?.content ?? ""
  useEffect(() => {
    if (!replyId) return
    const timer = window.setTimeout(
      () => onReplyFinished(replyContent),
      REPLY_SETTLE_MS,
    )
    return () => window.clearTimeout(timer)
  }, [replyId, replyContent])

  useEffect(() => {
    let disposed = false
    const load = () =>
      getComputeState()
        .then((state) => {
          if (!disposed) {
            setCompitas(Array.isArray(state?.compitas) ? state.compitas : [])
          }
        })
        .catch(() => {})
    void load()
    const timer = window.setInterval(load, 10000)
    return () => {
      disposed = true
      window.clearInterval(timer)
    }
  }, [])

  useEffect(() => {
    if (!searchOpen) {
      setSearchResults([])
      return
    }
    const query = searchQuery.trim().toLowerCase()
    if (!query) {
      setSearchResults([])
      return
    }
    let cancelled = false
    const timer = window.setTimeout(() => {
      void Promise.all(
        sessions.map(async (session) => {
          try {
            const detail = await getSessionHistory(session.id)
            const matched = detail.messages
              .map((message) => message.content)
              .join("\n")
              .toLowerCase()
            if (
              matched.includes(query) ||
              `${session.title} ${session.preview}`
                .toLowerCase()
                .includes(query)
            ) {
              const hit = detail.messages
                .map((message) => message.content)
                .find((content) => content.toLowerCase().includes(query))
              return { session, matched: hit ?? session.preview }
            }
          } catch {
            // A deleted or unavailable session is not a search result.
          }
          return null
        }),
      ).then((matches) => {
        if (!cancelled) {
          setSearchResults(
            matches.filter(
              (match): match is { session: SessionSummary; matched: string } =>
                match !== null,
            ),
          )
        }
      })
    }, 250)
    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [searchOpen, searchQuery, sessions])

  const mentionMatch = input.match(/(?:^|\s)@([^\s]*)$/)
  const mentionQuery = (mentionMatch?.[1] ?? "").toLowerCase()
  const mentionSuggestions = mentionMatch
    ? compitas
        .filter((compita) => compita.name.toLowerCase().includes(mentionQuery))
        .slice(0, 6)
        .map((compita) => ({
          id: compita.id,
          label: compita.name,
          insert: `@${compita.name} `,
        }))
    : []

  const lastUserMessage =
    [...messages].reverse().find((message) => message.role === "user")
      ?.content ?? ""

  const handleEditLast = () => {
    if (lastUserMessage) setInput(lastUserMessage)
  }
  const handleRegenerateLast = () => {
    if (
      lastUserMessage &&
      canInput &&
      sendMessage({
        content: lastUserMessage,
        attachments: [],
        module: selectedModule,
        selection,
        temporary: temporaryChat,
      })
    ) {
      setInput("")
    }
  }
  const handleBranchLast = () => {
    if (!lastUserMessage) return
    handsFree.end()
    void newChat()
    setInput(lastUserMessage)
  }
  const handleExportMarkdown = () => {
    const markdown = messages
      .map((message) =>
        message.role === "assistant"
          ? `## Compa\n\n${message.content}`
          : `## You\n\n${message.content}`,
      )
      .join("\n\n")
    const blob = new Blob([markdown], { type: "text/markdown;charset=utf-8" })
    const url = URL.createObjectURL(blob)
    const anchor = document.createElement("a")
    anchor.href = url
    anchor.download = "compa-chat.md"
    anchor.click()
    URL.revokeObjectURL(url)
  }

  const handleSend = () => {
    if ((!input.trim() && attachments.length === 0) || !canInput) return
    if (
      sendMessage({
        content: input,
        attachments,
        module: selectedModule,
        selection,
        temporary: temporaryChat,
      })
    ) {
      setInput("")
      setAttachments([])
    }
  }

  const handleAddImages = () => {
    if (!canInput) return
    fileInputRef.current?.click()
  }

  const handleRemoveAttachment = (index: number) => {
    setAttachments((prev) => prev.filter((_, itemIndex) => itemIndex !== index))
  }

  const appendFiles = async (files: readonly File[]) => {
    if (!canInput || files.length === 0) {
      return
    }

    const nextAttachments = await buildChatAttachments(files, t)
    if (nextAttachments.length === 0) {
      return
    }

    setAttachments((prev) => [...prev, ...nextAttachments])
  }

  const handleImageSelection = async (event: ChangeEvent<HTMLInputElement>) => {
    const files = Array.from(event.target.files ?? [])
    event.target.value = ""

    if (files.length === 0) {
      return
    }

    await appendFiles(files)
  }

  const resetDragState = () => {
    dragDepthRef.current = 0
    setIsDragActive(false)
  }

  const handleComposerPaste = async (
    event: ClipboardEvent<HTMLTextAreaElement>,
  ) => {
    const files = getTransferredFiles(event.clipboardData)
    if (files.length === 0) {
      return
    }

    await appendFiles(files)
  }

  const handleComposerDragEnter = (event: DragEvent<HTMLDivElement>) => {
    if (!hasFileTransfer(event.dataTransfer)) {
      return
    }

    event.preventDefault()
    if (!canInput) {
      return
    }
    dragDepthRef.current += 1
    setIsDragActive(true)
  }

  const handleComposerDragLeave = (event: DragEvent<HTMLDivElement>) => {
    if (!hasFileTransfer(event.dataTransfer)) {
      return
    }

    event.preventDefault()
    if (!canInput) {
      resetDragState()
      return
    }
    dragDepthRef.current = Math.max(0, dragDepthRef.current - 1)
    if (dragDepthRef.current === 0) {
      setIsDragActive(false)
    }
  }

  const handleComposerDragOver = (event: DragEvent<HTMLDivElement>) => {
    if (!hasFileTransfer(event.dataTransfer)) {
      return
    }

    event.preventDefault()
    event.dataTransfer.dropEffect = canInput ? "copy" : "none"
  }

  const handleComposerDrop = async (event: DragEvent<HTMLDivElement>) => {
    if (!hasFileTransfer(event.dataTransfer)) {
      return
    }

    event.preventDefault()
    const files = getTransferredFiles(event.dataTransfer)
    resetDragState()

    if (!canInput || files.length === 0) {
      return
    }

    await appendFiles(files)
  }

  const canSubmit =
    canInput && (Boolean(input.trim()) || attachments.length > 0)

  return (
    <div className="bg-background/95 flex h-full flex-col">
      <PageHeader
        title={t("navigation.chat")}
        className={`h-auto min-h-14 flex-wrap gap-y-2 pb-2 transition-shadow ${
          hasScrolled ? "shadow-xs" : "shadow-none"
        }`}
        titleExtra={
          <div className="flex min-w-0 items-center gap-2">
            <ModelSelector
              selection={selection}
              defaultSelection={defaultSelection}
              targets={selectionTargets}
              routes={selectionRoutes}
              disabled={modelsLoading}
              onValueChange={setSelection}
            />
            {/* The connector gesture: selecting a module scopes the agent to
                it for the turn and loads that module's overlay and skills. */}
            <ModuleSelector
              value={selectedModule}
              onValueChange={(id) =>
                setSelectedModule(id === NO_MODULE ? "" : id)
              }
              onAvailableChange={setModuleCount}
            />
          </div>
        }
      >
        {calls.target && (
          <Button
            type="button"
            size="sm"
            variant="outline"
            aria-label={t("call.start")}
            onClick={startCall}
            disabled={!canInput || call.active || isVoiceMessageRecording}
          >
            <IconPhoneCall className="size-4" />
            <span className="hidden sm:inline">{t("call.start")}</span>
          </Button>
        )}
        <DropdownMenu>
          <Tooltip delayDuration={500}>
            <TooltipTrigger asChild>
              <DropdownMenuTrigger asChild>
                <Button
                  variant="ghost"
                  size="icon"
                  className="text-muted-foreground hover:text-foreground size-9"
                  aria-label={t("chat.showAssistantDetails")}
                >
                  <IconAdjustmentsHorizontal className="size-4.5" />
                </Button>
              </DropdownMenuTrigger>
            </TooltipTrigger>
            <TooltipContent>{t("chat.showAssistantDetails")}</TooltipContent>
          </Tooltip>
          <DropdownMenuContent align="end" className="w-56">
            <DropdownMenuLabel>
              {t("chat.showAssistantDetails")}
            </DropdownMenuLabel>
            <DropdownMenuRadioGroup
              value={assistantDetailVisibility}
              onValueChange={(value) =>
                setAssistantDetailVisibility(value as AssistantDetailVisibility)
              }
            >
              {assistantDetailVisibilityOptions.map((option) => (
                <DropdownMenuRadioItem key={option.value} value={option.value}>
                  {option.label}
                </DropdownMenuRadioItem>
              ))}
            </DropdownMenuRadioGroup>
          </DropdownMenuContent>
        </DropdownMenu>

        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              variant="ghost"
              size="icon"
              className="text-muted-foreground hover:text-foreground size-9"
              aria-label={t("m3.hygiene")}
              title={t("m3.hygiene")}
            >
              <IconGitBranch className="size-4" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-48">
            <DropdownMenuLabel>{t("m3.hygiene")}</DropdownMenuLabel>
            <DropdownMenuItem onSelect={handleEditLast}>
              {t("m3.editLast")}
            </DropdownMenuItem>
            <DropdownMenuItem
              disabled={!lastUserMessage || !canInput}
              onSelect={handleRegenerateLast}
            >
              <IconRefresh className="mr-2 size-3.5" />
              {t("m3.regenerateLast")}
            </DropdownMenuItem>
            <DropdownMenuItem
              disabled={!lastUserMessage}
              onSelect={handleBranchLast}
            >
              <IconGitBranch className="mr-2 size-3.5" />
              {t("m3.branchLast")}
            </DropdownMenuItem>
            <DropdownMenuItem
              disabled={messages.length === 0}
              onSelect={handleExportMarkdown}
            >
              <IconDownload className="mr-2 size-3.5" />
              {t("m3.exportMarkdown")}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>

        <Button
          variant="secondary"
          size="sm"
          onClick={() => {
            handsFree.end()
            newChat()
          }}
          className="h-9 gap-2"
          aria-label={t("chat.newChat")}
        >
          <IconPlus className="size-4" />
          <span className="hidden sm:inline">{t("chat.newChat")}</span>
        </Button>

        <SessionHistoryMenu
          sessions={sessions}
          activeSessionId={activeSessionId}
          hasMore={hasMore}
          loadError={loadError}
          loadErrorMessage={loadErrorMessage}
          observerRef={observerRef}
          onOpenChange={(open) => {
            if (open) {
              void loadSessions(true)
            }
          }}
          onSwitchSession={(id) => {
            handsFree.end()
            return switchSession(id)
          }}
          onDeleteSession={handleDeleteSession}
        />
      </PageHeader>

      <div
        ref={scrollRef}
        onScroll={handleScroll}
        className="min-h-0 flex-1 [scrollbar-gutter:stable] overflow-y-auto px-4 py-6 md:px-8 lg:px-24 xl:px-48"
      >
        <div
          role="log"
          aria-live="polite"
          aria-busy={isTurnActive}
          className="mx-auto flex w-full max-w-250 flex-col gap-8 pb-8"
        >
          {isHandsFree && (
            <div className="flex items-center justify-between gap-2 rounded-xl border border-emerald-500/30 bg-emerald-500/10 p-3 text-emerald-600 dark:text-emerald-400">
              <div role="status" className="flex min-w-0 items-center gap-2">
                <span className="size-2.5 shrink-0 animate-pulse rounded-full bg-emerald-500" />
                <span className="truncate text-xs font-medium">
                  {t("chat.voice.handsFreeStatus", {
                    status: t(`chat.voice.liveStatus.${liveStatus}`),
                  })}
                </span>
              </div>
              <Button
                size="sm"
                variant="ghost"
                className="h-6 shrink-0 text-xs text-red-500 hover:text-red-600"
                onClick={handleToggleLive}
              >
                {t("chat.voice.endHandsFree")}
              </Button>
            </div>
          )}

          {messages.length === 0 && !isTyping && (
            <ChatEmptyState
              modelAvailability={modelAvailability}
              gatewayState={gwState}
              hasModules={moduleCount > 0}
              onTryFree={() => void handleTryFree()}
              tryingFree={tryingFree}
            />
          )}

          {messages.map((msg) =>
            shouldShowAssistantMessage(assistantDetailVisibility, msg.kind) ? (
              <ChatMessageItem
                key={msg.id}
                message={msg}
                modelName={
                  msg.role === "assistant" && msg.modelName
                    ? formatModelLabel(
                        selectionLabel(msg.modelName, selectionTargets),
                      )
                    : undefined
                }
              />
            ) : null,
          )}

          {questions.map((question) => (
            <QuestionCard
              key={question.questionId}
              question={question}
              onAnswer={answerQuestion}
              onCancel={cancelQuestion}
            />
          ))}

          {approvals.map((approval) => (
            <ApprovalCard
              key={approval.approvalId}
              approval={approval}
              onApprove={(approvalId) => answerApproval(approvalId, true)}
              onDeny={(approvalId) => answerApproval(approvalId, false)}
            />
          ))}

          {/* While a question or approval waits, the card is the status, not
              Thinking. */}
          {isTyping && questions.length === 0 && approvals.length === 0 && (
            <TypingIndicator />
          )}
        </div>
      </div>

      <Dialog open={searchOpen} onOpenChange={setSearchOpen}>
        <DialogContent className="sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>{t("m3.searchChats")}</DialogTitle>
          </DialogHeader>
          <Input
            value={searchQuery}
            onChange={(event) => setSearchQuery(event.target.value)}
            placeholder={t("m3.searchPlaceholder")}
            aria-label={t("m3.searchChats")}
            autoFocus
          />
          <div className="max-h-80 space-y-2 overflow-y-auto">
            {searchQuery.trim() && searchResults.length === 0 && (
              <p className="text-muted-foreground text-sm">
                {t("m3.noSearchResults")}
              </p>
            )}
            {searchResults.map(({ session, matched }) => (
              <button
                key={session.id}
                type="button"
                className="hover:bg-muted/60 flex w-full flex-col items-start gap-1 rounded-lg border px-3 py-2 text-left"
                onClick={() => {
                  setSearchOpen(false)
                  handsFree.end()
                  void switchSession(session.id)
                }}
              >
                <span className="text-sm font-medium">{session.title}</span>
                <span className="text-muted-foreground line-clamp-2 text-xs">
                  {matched}
                </span>
              </button>
            ))}
          </div>
        </DialogContent>
      </Dialog>

      <input
        ref={fileInputRef}
        type="file"
        accept={CHAT_FILE_ACCEPT}
        multiple
        className="hidden"
        onChange={handleImageSelection}
      />

      {modelLoadError && (
        <div className="border-destructive/30 bg-destructive/10 mx-4 mt-3 flex items-center justify-between gap-3 rounded-lg border px-3 py-2 text-sm md:mx-8">
          <span className="text-destructive">
            {t("chat.selection.loadFailed", { error: modelLoadError })}
          </span>
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={modelsLoading}
            onClick={retryModelLoad}
          >
            {t("common.retry")}
          </Button>
        </div>
      )}

      {call.active && (
        <CallPanel
          state={call.state}
          onMute={call.mute}
          onStopTask={call.stopTask}
          onEnd={call.end}
        />
      )}
      {!call.active && call.state.ended?.error_code && (
        <CallNotice
          state={call.state}
          onDismiss={call.dismiss}
          onFallback={
            !isHandsFree &&
            shouldOfferHandsFree(
              activeSessionId,
              activeSessionId,
              call.state,
              canHandsFree,
              gwState === "running",
            )
              ? () => {
                  void prepareMeter().catch(playbackFailed)
                  void handsFree.start(false)
                }
              : undefined
          }
        />
      )}
      <ChatComposer
        input={input}
        autoFocus={quickCaptureKey > 0}
        autoFocusKey={quickCaptureKey}
        onAutoFocusConsumed={() => setQuickCaptureKey(0)}
        attachments={attachments}
        onInputChange={setInput}
        onAddImages={handleAddImages}
        onPaste={handleComposerPaste}
        onDragEnter={handleComposerDragEnter}
        onDragLeave={handleComposerDragLeave}
        onDragOver={handleComposerDragOver}
        onDrop={handleComposerDrop}
        onRemoveAttachment={handleRemoveAttachment}
        onSend={handleSend}
        onContextDetail={() => {
          if (
            sendMessage({
              content: "/context",
              attachments: [],
              selection,
              temporary: temporaryChat,
            })
          ) {
            setInput("")
          }
        }}
        temporaryChat={temporaryChat}
        onTemporaryChatChange={setTemporaryChat}
        onSearch={() => {
          setSearchQuery("")
          setSearchOpen(true)
        }}
        mentionSuggestions={mentionSuggestions}
        onMentionSelect={(mention) => {
          setInput((current) =>
            current.replace(
              /(^|\s)@[^\s]*$/,
              (_match, lead: string) => `${lead}${mention}`,
            ),
          )
        }}
        inputDisabledReason={inputDisabledReason}
        canSend={canSubmit}
        isDragActive={isDragActive}
        contextUsage={contextUsage}
        canDictate={voice.dictation && !call.active}
        canSpeak={voice.spokenReplies}
        voiceMode={activeVoiceMode}
        onVoiceModeChange={setVoiceMode}
        isRecording={isRecording}
        isTranscribing={isTranscribing}
        recordingSeconds={recordingSeconds}
        volume={volume}
        isLiveConnected={isHandsFree}
        liveStatus={liveStatus}
        onToggleRecord={handleToggleRecord}
        onCancelRecord={cancelRecording}
        onToggleLive={handleToggleLive}
        isAutoSpeak={isAutoSpeak}
        onToggleAutoSpeak={() => {
          if (isAutoSpeak) stopSpeaking()
          setIsAutoSpeak((prev) => !prev)
        }}
        voiceDisabled={
          call.active ||
          (activeVoiceMode === "push_to_talk" &&
            (!canInput || isVoiceMessageRecording))
        }
        isTurnActive={isTurnActive}
        onStopTurn={() => void stopChatSession(activeSessionId)}
        isSpeaking={isPlaying}
        onStopSpeaking={() => {
          handsFree.stopSpeaking()
          stopSpeaking()
        }}
        voiceMessageRecorder={
          voice.dictation && activeVoiceMode === "push_to_talk"
            ? (panel) => (
                <VoiceMessageRecorder
                  key={activeSessionId}
                  disabled={
                    !canInput || isRecording || isTranscribing || call.active
                  }
                  onStart={stopSpeaking}
                  onRecordingChange={setIsVoiceMessageRecording}
                  panel={panel}
                  onSend={(voice) =>
                    sendVoiceMessage({
                      content: "",
                      voice,
                      module: selectedModule,
                      selection,
                      temporary: temporaryChat,
                      sessionId: activeSessionId,
                    })
                  }
                />
              )
            : activeVoiceMode === "push_to_talk"
              ? () => (
                  <Link
                    to="/config/voice"
                    className="text-muted-foreground inline-flex min-h-8 items-center text-xs whitespace-nowrap underline underline-offset-4"
                  >
                    {t("chat.voice.setupVoice")}
                  </Link>
                )
              : undefined
        }
      />
    </div>
  )
}
