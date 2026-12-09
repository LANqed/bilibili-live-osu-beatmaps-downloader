export type LiveStatus = 'connecting' | 'connected' | 'reconnecting' | 'disconnected'

export type OsuVersion = 'stable' | 'lazer' | 'unknown' | 'none'

export interface OsuStatusDTO {
  running: boolean
  version: OsuVersion
  exePath?: string
  stableSongsDir?: string
}

export interface TosuStatusDTO {
  connected: boolean
  state: number
  stateName?: string
  beatmapId?: number
  beatmapsetId?: number
  artist?: string
  title?: string
  difficulty?: string
  error?: string
}

export type RequestStatus =
  | 'queued'
  | 'resolving'
  | 'downloading'
  | 'downloaded'
  | 'already_exists'
  | 'cooldown'
  | 'failed'

export interface BeatmapRequestRecord {
  id: string
  timestamp: string
  username: string
  origin: number
  raw: string
  beatmapId?: number
  beatmapsetId?: number
  artist?: string
  title?: string
  mirror?: string
  filePath?: string
  status: RequestStatus
  error?: string
  played?: boolean
}

export interface AppConfigDTO {
  roomId: number
  biliCookie: string
  downloadDir: string
  osuSongsDir: string
  tosuUrl: string
  historyFile: string
  autoOpen: boolean
  noVideo: boolean
  cooldownMs: number
  listenSuperchat: boolean
  webPort: number
  openWebUi: boolean
}

export interface AppStateDTO {
  liveStatus: LiveStatus
  realRoomId?: number
  liveDetail?: string
  osuStatus: OsuStatusDTO
  tosuStatus: TosuStatusDTO
  playingRequestId?: string
  config: AppConfigDTO
  requests: BeatmapRequestRecord[]
}

export interface WsEnvelope {
  type: 'state' | 'live_status' | 'osu_status' | 'tosu_status' | 'request_upsert'
  state?: AppStateDTO
  liveStatus?: LiveStatus
  realRoomId?: number
  liveDetail?: string
  osuStatus?: OsuStatusDTO
  tosuStatus?: TosuStatusDTO
  playingRequestId?: string
  request?: BeatmapRequestRecord
}
