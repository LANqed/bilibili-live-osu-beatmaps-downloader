import { useCallback, useEffect, useMemo, useState } from 'react'
import type { AppStateDTO, BeatmapRequestRecord, LiveStatus, RequestStatus, WsEnvelope } from './types'

type OverlayMode = 'queue' | 'downloading' | 'recent'
type OverlayTheme = 'dark' | 'light'

interface OverlayOptions {
  mode: OverlayMode
  theme: OverlayTheme
  max: number
  title: string
  hideEmpty: boolean
}

function parseOverlayOptions(): OverlayOptions {
  const params = new URLSearchParams(window.location.search)
  const rawMode = params.get('mode')
  const mode: OverlayMode =
    rawMode === 'downloading' || rawMode === 'recent' ? rawMode : 'queue'
  const theme: OverlayTheme = params.get('theme') === 'light' ? 'light' : 'dark'
  const parsedMax = Number(params.get('max'))
  const max = Number.isFinite(parsedMax) && parsedMax >= 1 && parsedMax <= 50 ? Math.floor(parsedMax) : 8
  const title = params.get('title')?.trim() || 'osu! 点图排队'
  const hideEmpty = params.get('hideEmpty') === '1' || params.get('hideEmpty') === 'true'
  return { mode, theme, max, title, hideEmpty }
}

const QUEUEABLE_STATUSES = new Set<RequestStatus>([
  'queued',
  'resolving',
  'downloading',
  'downloaded',
  'already_exists',
])

const ACTIVE_STATUSES = new Set<RequestStatus>(['queued', 'resolving', 'downloading'])

function formatMapLabel(req: BeatmapRequestRecord): string {
  if (req.artist && req.title) {
    return `${req.artist} - ${req.title}`
  }
  if (req.title) {
    return req.title
  }
  if (req.beatmapsetId) {
    return `Beatmapset #${req.beatmapsetId}`
  }
  if (req.beatmapId) {
    return `Beatmap #${req.beatmapId}`
  }
  return req.raw
}

function getStatusBadge(status: RequestStatus, isDark: boolean): {
  label: string
  bg: string
  color: string
  pulse?: boolean
} {
  switch (status) {
    case 'queued':
      return {
        label: '排队中',
        bg: isDark ? 'rgba(0, 0, 0, 0.24)' : 'rgba(255, 255, 255, 0.42)',
        color: isDark ? '#f8fafc' : '#1e293b',
      }
    case 'resolving':
      return {
        label: '解析中',
        bg: isDark ? 'rgba(0, 0, 0, 0.30)' : 'rgba(255, 255, 255, 0.52)',
        color: isDark ? '#e0e7ff' : '#1e3a8a',
        pulse: true,
      }
    case 'downloading':
      return {
        label: '下载中',
        bg: isDark ? 'rgba(0, 0, 0, 0.32)' : 'rgba(255, 255, 255, 0.52)',
        color: isDark ? '#fef08a' : '#9d174d',
        pulse: true,
      }
    case 'downloaded':
    case 'already_exists':
      return {
        label: '已就绪',
        bg: isDark ? 'rgba(0, 0, 0, 0.26)' : 'rgba(255, 255, 255, 0.50)',
        color: isDark ? '#bbf7d0' : '#065f46',
      }
    default:
      return {
        label: status,
        bg: isDark ? 'rgba(0, 0, 0, 0.24)' : 'rgba(255, 255, 255, 0.40)',
        color: isDark ? '#f1f5f9' : '#334155',
      }
  }
}

export default function Overlay() {
  const options = useMemo(() => parseOverlayOptions(), [])
  const [state, setState] = useState<AppStateDTO | null>(null)

  const fetchState = useCallback(async () => {
    try {
      const res = await fetch('/api/state')
      if (!res.ok) return
      const data = (await res.json()) as AppStateDTO
      setState(data)
    } catch {
      // ignore transient network errors in OBS
    }
  }, [])

  useEffect(() => {
    document.title = `${options.title} - OBS 悬浮窗`
    document.documentElement.style.background = 'transparent'
    document.body.style.background = 'transparent'
    document.body.style.margin = '0'
    document.body.style.padding = '0'
    document.body.style.overflow = 'hidden'

    void fetchState()

    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    let ws: WebSocket | null = null
    let timer: number | undefined
    let closed = false

    const connect = () => {
      if (closed) return
      ws = new WebSocket(`${proto}//${window.location.host}/api/ws`)
      ws.onmessage = (ev) => {
        try {
          const msg = JSON.parse(ev.data) as WsEnvelope
          if (msg.type === 'state' && msg.state) {
            setState(msg.state)
          } else if (msg.type === 'live_status' && msg.liveStatus) {
            setState((prev) =>
              prev
                ? {
                    ...prev,
                    liveStatus: msg.liveStatus as LiveStatus,
                    realRoomId: msg.realRoomId ?? 0,
                    liveDetail: msg.liveDetail ?? '',
                  }
                : prev,
            )
          } else if (msg.type === 'tosu_status' && msg.tosuStatus) {
            setState((prev) =>
              prev
                ? {
                    ...prev,
                    tosuStatus: msg.tosuStatus!,
                    playingRequestId: msg.playingRequestId ?? '',
                  }
                : prev,
            )
          } else if (msg.type === 'request_upsert' && msg.request) {
            setState((prev) => {
              if (!prev) return prev
              const idx = prev.requests.findIndex((r) => r.id === msg.request!.id)
              const next = [...prev.requests]
              if (idx >= 0) {
                next[idx] = msg.request!
              } else {
                next.unshift(msg.request!)
              }
              return { ...prev, requests: next.slice(0, 500) }
            })
          }
        } catch {
          // ignore malformed messages
        }
      }
      ws.onclose = () => {
        if (!closed) {
          timer = window.setTimeout(() => {
            void fetchState()
            connect()
          }, 2000)
        }
      }
    }

    connect()
    return () => {
      closed = true
      if (timer) window.clearTimeout(timer)
      ws?.close()
    }
  }, [fetchState, options.title])

  const playingId = state?.playingRequestId || ''

  const queueItems = useMemo(() => {
    const all = state?.requests ?? []
    if (options.mode === 'downloading') {
      return all.filter((r) => ACTIVE_STATUSES.has(r.status) && !r.played).reverse()
    }
    if (options.mode === 'recent') {
      return all.filter((r) => QUEUEABLE_STATUSES.has(r.status))
    }
    // Default 'queue' mode: unplayed valid requests in FIFO order, with the currently playing item pinned first.
    const unplayed = all.filter((r) => QUEUEABLE_STATUSES.has(r.status) && !r.played).reverse()
    if (!playingId) {
      return unplayed
    }
    const idx = unplayed.findIndex((r) => r.id === playingId)
    if (idx <= 0) {
      return unplayed
    }
    return [unplayed[idx], ...unplayed.slice(0, idx), ...unplayed.slice(idx + 1)]
  }, [state, options.mode, playingId])

  const hasPlayingInList = Boolean(playingId && queueItems.some((r) => r.id === playingId))

  const visibleItems = queueItems.slice(0, options.max)
  const overflowCount = Math.max(0, queueItems.length - visibleItems.length)

  if (options.hideEmpty && queueItems.length === 0) {
    return null
  }

  const isDark = options.theme === 'dark'
  const liveConnected = state?.liveStatus === 'connected'
  const liveConnecting = state?.liveStatus === 'connecting' || state?.liveStatus === 'reconnecting'

  const dotColor = liveConnected ? '#22c55e' : liveConnecting ? '#f59e0b' : '#94a3b8'

  return (
    <>
      <style>{`
        html, body, #root {
          background: transparent !important;
          margin: 0;
          padding: 0;
          overflow: hidden;
          font-family: "Roboto", "Noto Sans SC", "Microsoft YaHei", sans-serif;
          -webkit-font-smoothing: antialiased;
        }
        @keyframes overlaySlideIn {
          from {
            opacity: 0;
            transform: translateY(-6px);
          }
          to {
            opacity: 1;
            transform: translateY(0);
          }
        }
        @keyframes overlayPulse {
          0%, 100% { opacity: 1; }
          50% { opacity: 0.55; }
        }
      `}</style>
      <div
        style={{
          padding: 12,
          boxSizing: 'border-box',
          width: '100%',
        }}
      >
        <div
          style={{
            background: 'rgba(57, 197, 187, 0.7)',
            backdropFilter: 'blur(8px)',
            WebkitBackdropFilter: 'blur(8px)',
            border: isDark
              ? '1px solid rgba(255, 255, 255, 0.28)'
              : '1px solid rgba(15, 23, 42, 0.18)',
            borderRadius: 6,
            boxShadow: '0 6px 20px rgba(0, 0, 0, 0.25)',
            overflow: 'hidden',
            color: isDark ? '#ffffff' : '#0f172a',
          }}
        >
          {/* Header */}
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              padding: '10px 12px',
              background: isDark ? 'rgba(0, 0, 0, 0.16)' : 'rgba(255, 255, 255, 0.22)',
              borderBottom: isDark
                ? '1px solid rgba(255, 255, 255, 0.18)'
                : '1px solid rgba(15, 23, 42, 0.10)',
            }}
          >
            <div style={{ display: 'flex', alignItems: 'center', gap: 9, minWidth: 0 }}>
              <span
                style={{
                  width: 9,
                  height: 9,
                  borderRadius: '50%',
                  background: dotColor,
                  boxShadow: liveConnected ? '0 0 8px rgba(34, 197, 94, 0.85)' : 'none',
                  flexShrink: 0,
                }}
              />
              <span
                style={{
                  fontSize: 15,
                  fontWeight: 700,
                  letterSpacing: '0.02em',
                  whiteSpace: 'nowrap',
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  textShadow: isDark ? '0 1px 2px rgba(0,0,0,0.35)' : 'none',
                }}
              >
                {options.title}
              </span>
            </div>
            <span
              style={{
                fontSize: 12,
                fontWeight: 600,
                padding: '2px 8px',
                borderRadius: 4,
                background: isDark ? 'rgba(0, 0, 0, 0.22)' : 'rgba(255, 255, 255, 0.38)',
                color: isDark ? '#ffffff' : '#0f172a',
                whiteSpace: 'nowrap',
                flexShrink: 0,
              }}
            >
              排队 {queueItems.length} 首
            </span>
          </div>

          {/* List */}
          <div style={{ padding: '8px 10px 10px' }}>
            {visibleItems.length === 0 ? (
              <div
                style={{
                  padding: '18px 8px',
                  textAlign: 'center',
                  fontSize: 13,
                  color: isDark ? 'rgba(255, 255, 255, 0.85)' : 'rgba(15, 23, 42, 0.78)',
                  textShadow: isDark ? '0 1px 2px rgba(0,0,0,0.25)' : 'none',
                }}
              >
                当前暂无排队点图，发弹幕 osu 谱面ID 即可点歌
              </div>
            ) : (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                {visibleItems.map((req, idx) => {
                  const isPlaying = Boolean(playingId && req.id === playingId)
                  const isFirst = isPlaying || (!hasPlayingInList && idx === 0 && options.mode !== 'recent')
                  const badge = isPlaying
                    ? {
                        label: '正在游玩',
                        bg: isDark ? '#ffffff' : '#0f172a',
                        color: isDark ? '#0f766e' : '#ffffff',
                        pulse: true,
                      }
                    : getStatusBadge(req.status, isDark)
                  const mapTitle = formatMapLabel(req)
                  const rankNumber = hasPlayingInList ? idx : idx + 1

                  return (
                    <div
                      key={req.id}
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        gap: 10,
                        padding: '8px 10px',
                        borderRadius: 4,
                        background: isFirst
                          ? isDark
                            ? 'rgba(0, 0, 0, 0.24)'
                            : 'rgba(255, 255, 255, 0.36)'
                          : isDark
                            ? 'rgba(0, 0, 0, 0.14)'
                            : 'rgba(255, 255, 255, 0.20)',
                        border: isFirst
                          ? isDark
                            ? '1px solid rgba(255, 255, 255, 0.45)'
                            : '1px solid rgba(15, 23, 42, 0.24)'
                          : isDark
                            ? '1px solid rgba(255, 255, 255, 0.14)'
                            : '1px solid rgba(15, 23, 42, 0.10)',
                        animation: 'overlaySlideIn 220ms ease-out',
                      }}
                    >
                      {/* Queue rank badge */}
                      <div
                        style={{
                          width: 24,
                          height: 24,
                          borderRadius: 4,
                          display: 'flex',
                          alignItems: 'center',
                          justifyContent: 'center',
                          fontSize: 12,
                          fontWeight: 700,
                          flexShrink: 0,
                          background: isFirst
                            ? isDark
                              ? '#ffffff'
                              : '#0f172a'
                            : isDark
                              ? 'rgba(255, 255, 255, 0.20)'
                              : 'rgba(15, 23, 42, 0.14)',
                          color: isFirst
                            ? isDark
                              ? '#0f766e'
                              : '#ffffff'
                            : isDark
                              ? '#ffffff'
                              : '#0f172a',
                        }}
                      >
                        {isPlaying ? (
                          <svg width="12" height="12" viewBox="0 0 24 24" fill="currentColor">
                            <path d="M8 5v14l11-7z" />
                          </svg>
                        ) : (
                          rankNumber
                        )}
                      </div>

                      {/* Song + Requester */}
                      <div style={{ flex: 1, minWidth: 0 }}>
                        <div
                          style={{
                            fontSize: 14,
                            fontWeight: 600,
                            lineHeight: 1.3,
                            whiteSpace: 'nowrap',
                            overflow: 'hidden',
                            textOverflow: 'ellipsis',
                            textShadow: isDark ? '0 1px 2px rgba(0,0,0,0.35)' : 'none',
                          }}
                        >
                          {mapTitle}
                        </div>
                        <div
                          style={{
                            marginTop: 3,
                            display: 'flex',
                            alignItems: 'center',
                            gap: 6,
                            fontSize: 12,
                            color: isDark ? 'rgba(255, 255, 255, 0.85)' : '#1e293b',
                            minWidth: 0,
                          }}
                        >
                          <span
                            style={{
                              display: 'inline-flex',
                              alignItems: 'center',
                              gap: 4,
                              fontWeight: 600,
                              color: isDark ? '#fef08a' : '#0f172a',
                              textShadow: isDark ? '0 1px 2px rgba(0,0,0,0.35)' : 'none',
                              whiteSpace: 'nowrap',
                              overflow: 'hidden',
                              textOverflow: 'ellipsis',
                              maxWidth: '72%',
                            }}
                          >
                            <svg
                              width="12"
                              height="12"
                              viewBox="0 0 24 24"
                              fill="currentColor"
                              style={{ flexShrink: 0, opacity: 0.95 }}
                            >
                              <path d="M12 12c2.7 0 4.8-2.1 4.8-4.8S14.7 2.4 12 2.4 7.2 4.5 7.2 7.2 9.3 12 12 12zm0 2.4c-3.2 0-9.6 1.6-9.6 4.8v2.4h19.2v-2.4c0-3.2-6.4-4.8-9.6-4.8z" />
                            </svg>
                            <span
                              style={{
                                whiteSpace: 'nowrap',
                                overflow: 'hidden',
                                textOverflow: 'ellipsis',
                              }}
                            >
                              {req.username}
                            </span>
                          </span>
                          {req.beatmapsetId ? (
                            <span
                              style={{
                                opacity: 0.78,
                                fontSize: 11,
                                whiteSpace: 'nowrap',
                                flexShrink: 0,
                              }}
                            >
                              #{req.beatmapsetId}
                            </span>
                          ) : null}
                        </div>
                      </div>

                      {/* Status badge */}
                      <span
                        style={{
                          fontSize: 11,
                          fontWeight: 600,
                          padding: '3px 7px',
                          borderRadius: 4,
                          background: badge.bg,
                          color: badge.color,
                          whiteSpace: 'nowrap',
                          flexShrink: 0,
                          animation: badge.pulse ? 'overlayPulse 1.4s ease-in-out infinite' : undefined,
                        }}
                      >
                        {badge.label}
                      </span>
                    </div>
                  )
                })}
              </div>
            )}

            {overflowCount > 0 && (
              <div
                style={{
                  marginTop: 8,
                  paddingTop: 6,
                  textAlign: 'center',
                  fontSize: 12,
                  fontWeight: 500,
                  color: isDark ? 'rgba(255, 255, 255, 0.88)' : 'rgba(15, 23, 42, 0.82)',
                  borderTop: isDark
                    ? '1px dashed rgba(255, 255, 255, 0.24)'
                    : '1px dashed rgba(15, 23, 42, 0.16)',
                }}
              >
                还有 {overflowCount} 首正在排队…
              </div>
            )}
          </div>
        </div>
      </div>
    </>
  )
}
