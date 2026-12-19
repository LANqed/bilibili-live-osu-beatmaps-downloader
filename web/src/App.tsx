import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  Alert,
  AppBar,
  Badge,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  Container,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Divider,
  FormControl,
  FormControlLabel,
  Grid,
  IconButton,
  InputLabel,
  LinearProgress,
  MenuItem,
  Paper,
  Select,
  Snackbar,
  Stack,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  TextField,
  Toolbar,
  Tooltip,
  Typography,
} from '@mui/material'
import CheckCircleOutlineIcon from '@mui/icons-material/CheckCircleOutline'
import CloudDownloadIcon from '@mui/icons-material/CloudDownload'
import ContentCopyIcon from '@mui/icons-material/ContentCopy'
import DeleteSweepIcon from '@mui/icons-material/DeleteSweep'
import DoneAllIcon from '@mui/icons-material/DoneAll'
import FolderOpenIcon from '@mui/icons-material/FolderOpen'
import LaunchIcon from '@mui/icons-material/Launch'
import MusicNoteIcon from '@mui/icons-material/MusicNote'
import OpenInNewIcon from '@mui/icons-material/OpenInNew'
import PictureInPictureAltIcon from '@mui/icons-material/PictureInPictureAlt'
import RefreshIcon from '@mui/icons-material/Refresh'
import ReplayIcon from '@mui/icons-material/Replay'
import SendIcon from '@mui/icons-material/Send'
import SettingsIcon from '@mui/icons-material/Settings'
import SystemUpdateAltIcon from '@mui/icons-material/SystemUpdateAlt'
import type {
  AppConfigDTO,
  AppStateDTO,
  BeatmapRequestRecord,
  LiveStatus,
  OsuStatusDTO,
  RequestStatus,
  TosuStatusDTO,
  WsEnvelope,
} from './types'

function formatOsuChip(osu?: OsuStatusDTO): {
  label: string
  color: 'success' | 'info' | 'default'
  tooltip: string
} {
  if (!osu || !osu.running) {
    const songsInfo = osu?.stableSongsDir ? `Songs 目录: ${osu.stableSongsDir}` : '未检测到 Stable Songs 目录'
    return {
      label: 'osu! 未运行',
      color: 'default',
      tooltip: `未检测到运行中的 osu!；${songsInfo}`,
    }
  }
  switch (osu.version) {
    case 'stable':
      return {
        label: 'osu! Stable 运行中',
        color: 'success',
        tooltip: osu.exePath || 'osu! Stable',
      }
    case 'lazer':
      return {
        label: 'osu! lazer 运行中',
        color: 'info',
        tooltip: osu.exePath || 'osu! lazer',
      }
    default:
      return {
        label: 'osu! 运行中 (未知版本)',
        color: 'info',
        tooltip: osu.exePath || 'osu!.exe',
      }
  }
}

function formatTosuChip(tosu?: TosuStatusDTO): {
  label: string
  color: 'success' | 'secondary' | 'default'
  tooltip: string
} {
  if (!tosu || !tosu.connected) {
    return {
      label: 'tosu 未连接',
      color: 'default',
      tooltip: tosu?.error ? `tosu 状态：${tosu.error}` : '未检测到本地 tosu（http://127.0.0.1:24050/json）',
    }
  }
  const song = tosu.artist && tosu.title ? `${tosu.artist} - ${tosu.title}` : tosu.title || ''
  const diff = tosu.difficulty ? ` [${tosu.difficulty}]` : ''
  const detail = song ? `${tosu.stateName || '运行中'}: ${song}${diff}` : `tosu ${tosu.stateName || '已连接'}`
  if (tosu.state === 2) {
    return {
      label: 'tosu 游玩中',
      color: 'secondary',
      tooltip: detail,
    }
  }
  return {
    label: 'tosu 已连接',
    color: 'success',
    tooltip: detail,
  }
}

function formatLiveChip(state: AppStateDTO | null): {
  label: string
  color: 'success' | 'warning' | 'error' | 'default'
  tooltip: string
} {
  if (!state) {
    return { label: '直播间未连接', color: 'error', tooltip: '尚未连接到后端服务' }
  }
  const room = state.realRoomId || state.config.roomId
  const tooltip = state.liveDetail || (room > 0 ? `B 站直播间 ${room}` : '请在设置中配置直播间房间号')
  switch (state.liveStatus) {
    case 'connected':
      return {
        label: room > 0 ? `直播间 ${room} 已连接` : '直播间已连接',
        color: 'success',
        tooltip,
      }
    case 'connecting':
      return {
        label: '直播间连接中',
        color: 'warning',
        tooltip,
      }
    case 'reconnecting':
      return {
        label: '直播间重连中',
        color: 'warning',
        tooltip,
      }
    default:
      return {
        label: state.config.roomId > 0 ? '直播间未连接' : '未设置房间号',
        color: state.config.roomId > 0 ? 'error' : 'warning',
        tooltip,
      }
  }
}

const REQUEST_STATUS_META: Record<
  RequestStatus,
  { label: string; color: 'default' | 'primary' | 'secondary' | 'success' | 'warning' | 'error' }
> = {
  queued: { label: '排队中', color: 'default' },
  resolving: { label: '解析铺面中', color: 'primary' },
  downloading: { label: '下载中', color: 'secondary' },
  downloaded: { label: '已下载', color: 'success' },
  already_exists: { label: '本地已存在', color: 'success' },
  cooldown: { label: '冷却跳过', color: 'warning' },
  failed: { label: '失败', color: 'error' },
}

const QUEUEABLE_STATUSES = new Set<RequestStatus>([
  'queued',
  'resolving',
  'downloading',
  'downloaded',
  'already_exists',
])

export default function App() {
  const [state, setState] = useState<AppStateDTO | null>(null)
  const [testInput, setTestInput] = useState('')
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [obsOpen, setObsOpen] = useState(false)
  const [updateOpen, setUpdateOpen] = useState(false)
  const [checkingUpdate, setCheckingUpdate] = useState(false)
  const [obsMode, setObsMode] = useState<'queue' | 'downloading' | 'recent'>('queue')
  const [obsTheme, setObsTheme] = useState<'dark' | 'light'>('dark')
  const [obsMax, setObsMax] = useState(8)
  const [obsTitle, setObsTitle] = useState('osu! 点图排队')
  const [obsHideEmpty, setObsHideEmpty] = useState(false)
  const [draftConfig, setDraftConfig] = useState<AppConfigDTO | null>(null)
  const [saving, setSaving] = useState(false)
  const [snack, setSnack] = useState<{ open: boolean; message: string; severity: 'success' | 'info' | 'error' }>({
    open: false,
    message: '',
    severity: 'info',
  })

  const showSnack = useCallback((message: string, severity: 'success' | 'info' | 'error' = 'info') => {
    setSnack({ open: true, message, severity })
  }, [])

  const fetchState = useCallback(async () => {
    try {
      const res = await fetch('/api/state')
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      const data = (await res.json()) as AppStateDTO
      setState(data)
    } catch (err) {
      showSnack(`获取状态失败: ${err instanceof Error ? err.message : String(err)}`, 'error')
    }
  }, [showSnack])

  useEffect(() => {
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
          } else if (msg.type === 'osu_status' && msg.osuStatus) {
            setState((prev) =>
              prev
                ? {
                    ...prev,
                    osuStatus: msg.osuStatus!,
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
          } else if (msg.type === 'update_info' && msg.updateInfo) {
            setState((prev) =>
              prev
                ? {
                    ...prev,
                    updateInfo: msg.updateInfo!,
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
          timer = window.setTimeout(connect, 2000)
        }
      }
    }

    connect()
    return () => {
      closed = true
      if (timer) window.clearTimeout(timer)
      ws?.close()
    }
  }, [fetchState])

  const stats = useMemo(() => {
    const list = state?.requests ?? []
    return {
      total: list.length,
      completed: list.filter((r) => r.status === 'downloaded' || r.status === 'already_exists').length,
      active: list.filter((r) => r.status === 'queued' || r.status === 'resolving' || r.status === 'downloading').length,
      failed: list.filter((r) => r.status === 'failed').length,
      overlayQueue: list.filter((r) => QUEUEABLE_STATUSES.has(r.status) && !r.played).length,
    }
  }, [state])

  const obsOverlayUrl = useMemo(() => {
    const url = new URL('/overlay', window.location.origin)
    if (obsMode !== 'queue') url.searchParams.set('mode', obsMode)
    if (obsTheme !== 'dark') url.searchParams.set('theme', obsTheme)
    if (obsMax !== 8) url.searchParams.set('max', String(obsMax))
    const trimmedTitle = obsTitle.trim()
    if (trimmedTitle && trimmedTitle !== 'osu! 点图排队') {
      url.searchParams.set('title', trimmedTitle)
    }
    if (obsHideEmpty) url.searchParams.set('hideEmpty', '1')
    return url.toString()
  }, [obsMode, obsTheme, obsMax, obsTitle, obsHideEmpty])

  const handleManualSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    const trimmed = testInput.trim()
    if (!trimmed) return
    try {
      const res = await fetch('/api/test-request', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ message: trimmed }),
      })
      if (!res.ok) {
        const text = await res.text()
        throw new Error(text || `HTTP ${res.status}`)
      }
      setTestInput('')
      showSnack('已加入点图队列', 'success')
    } catch (err) {
      showSnack(`提交失败: ${err instanceof Error ? err.message : String(err)}`, 'error')
    }
  }

  const handleOpenPath = async (filePath?: string) => {
    try {
      const res = await fetch('/api/open', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ filePath: filePath ?? '' }),
      })
      if (!res.ok) {
        const text = (await res.text()).trim()
        throw new Error(text || `HTTP ${res.status}`)
      }
      showSnack(filePath ? '正在导入到当前运行的 osu!' : '正在打开下载目录', 'info')
    } catch (err) {
      showSnack(`${err instanceof Error ? err.message : String(err)}`, 'error')
    }
  }

  const handleReconnect = async () => {
    try {
      const res = await fetch('/api/reconnect', { method: 'POST' })
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      showSnack('正在重连 B 站直播间...', 'info')
    } catch (err) {
      showSnack(`重连失败: ${err instanceof Error ? err.message : String(err)}`, 'error')
    }
  }

  const handleClearHistory = async () => {
    try {
      const res = await fetch('/api/history/clear', { method: 'POST' })
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      showSnack('已清空点图历史记录', 'info')
    } catch (err) {
      showSnack(`清空失败: ${err instanceof Error ? err.message : String(err)}`, 'error')
    }
  }

  const handleToggleQueueItem = async (id: string, played: boolean) => {
    try {
      const res = await fetch('/api/queue/toggle', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id, played }),
      })
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      showSnack(played ? '已移出 OBS 排队悬浮窗' : '已重新加入 OBS 排队悬浮窗', 'info')
    } catch (err) {
      showSnack(`操作失败: ${err instanceof Error ? err.message : String(err)}`, 'error')
    }
  }

  const handleClearQueue = async () => {
    try {
      const res = await fetch('/api/queue/clear', { method: 'POST' })
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      showSnack('已清空当前 OBS 排队列表（历史记录保留）', 'info')
    } catch (err) {
      showSnack(`清空排队失败: ${err instanceof Error ? err.message : String(err)}`, 'error')
    }
  }

  const handleCopyObsUrl = async () => {
    try {
      await navigator.clipboard.writeText(obsOverlayUrl)
      showSnack('已复制 OBS 悬浮窗地址', 'success')
    } catch {
      showSnack('复制失败，请手动选中地址复制', 'error')
    }
  }

  const handleCheckUpdate = async () => {
    setCheckingUpdate(true)
    try {
      const res = await fetch('/api/update/check', { method: 'POST' })
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      const info = await res.json()
      setState((prev) => (prev ? { ...prev, updateInfo: info } : prev))
      if (info.error) {
        showSnack(info.error, 'error')
      } else if (info.hasUpdate) {
        showSnack(`发现新版本 ${info.latestVersion}`, 'success')
      } else if (info.latestVersion) {
        showSnack(`已是最新版本（${info.latestVersion}）`, 'info')
      }
    } catch (err) {
      showSnack(`检查更新失败: ${err instanceof Error ? err.message : String(err)}`, 'error')
    } finally {
      setCheckingUpdate(false)
    }
  }

  const handleOpenSettings = () => {
    if (!state) return
    setDraftConfig({ ...state.config })
    setSettingsOpen(true)
  }

  const handleSaveSettings = async () => {
    if (!draftConfig) return
    setSaving(true)
    try {
      const res = await fetch('/api/config', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(draftConfig),
      })
      if (!res.ok) {
        const text = await res.text()
        throw new Error(text || `HTTP ${res.status}`)
      }
      const updated = (await res.json()) as AppStateDTO
      setState(updated)
      setSettingsOpen(false)
      showSnack('配置已保存并应用', 'success')
    } catch (err) {
      showSnack(`保存失败: ${err instanceof Error ? err.message : String(err)}`, 'error')
    } finally {
      setSaving(false)
    }
  }

  const liveChip = formatLiveChip(state)
  const osuChip = formatOsuChip(state?.osuStatus)
  const tosuChip = formatTosuChip(state?.tosuStatus)

  return (
    <Box sx={{ minHeight: '100vh', bgcolor: 'background.default', pb: 6 }}>
      <AppBar position="sticky">
        <Toolbar>
          <MusicNoteIcon sx={{ mr: 1.5 }} />
          <Typography variant="h6" component="div" sx={{ flexGrow: 1 }}>
            Bilibili 直播 osu! 点图助手
          </Typography>

          <Stack direction="row" spacing={1} alignItems="center">
            <Tooltip title={osuChip.tooltip}>
              <Chip
                size="small"
                color={osuChip.color}
                label={osuChip.label}
                sx={
                  osuChip.color === 'default'
                    ? { color: 'white', borderColor: 'rgba(255,255,255,0.6)' }
                    : undefined
                }
                variant={osuChip.color === 'default' ? 'outlined' : 'filled'}
              />
            </Tooltip>
            <Tooltip title={tosuChip.tooltip}>
              <Chip
                size="small"
                color={tosuChip.color}
                label={tosuChip.label}
                sx={
                  tosuChip.color === 'default'
                    ? { color: 'white', borderColor: 'rgba(255,255,255,0.6)' }
                    : undefined
                }
                variant={tosuChip.color === 'default' ? 'outlined' : 'filled'}
              />
            </Tooltip>
            <Tooltip title={liveChip.tooltip}>
              <Chip
                size="small"
                color={liveChip.color}
                label={liveChip.label}
                sx={{ fontWeight: 500 }}
              />
            </Tooltip>
            <Tooltip
              title={
                state?.updateInfo?.hasUpdate
                  ? `发现新版本 ${state.updateInfo.latestVersion}（点击查看更新说明）`
                  : `版本与更新追踪（当前 ${state?.updateInfo?.currentVersion || 'dev'}）`
              }
            >
              <IconButton color="inherit" onClick={() => setUpdateOpen(true)}>
                <Badge color="secondary" variant="dot" invisible={!state?.updateInfo?.hasUpdate}>
                  <SystemUpdateAltIcon />
                </Badge>
              </IconButton>
            </Tooltip>
            <Tooltip title="OBS 悬浮窗地址与配置">
              <IconButton color="inherit" onClick={() => setObsOpen(true)}>
                <PictureInPictureAltIcon />
              </IconButton>
            </Tooltip>
            <Tooltip title="重连 B 站直播间">
              <IconButton color="inherit" onClick={handleReconnect}>
                <RefreshIcon />
              </IconButton>
            </Tooltip>
            <Tooltip title="打开下载目录">
              <IconButton color="inherit" onClick={() => handleOpenPath()}>
                <FolderOpenIcon />
              </IconButton>
            </Tooltip>
            <Tooltip title="设置">
              <IconButton color="inherit" onClick={handleOpenSettings}>
                <SettingsIcon />
              </IconButton>
            </Tooltip>
          </Stack>
        </Toolbar>
        {stats.active > 0 && <LinearProgress color="secondary" />}
      </AppBar>

      <Container maxWidth="lg" sx={{ mt: 3 }}>
        {state?.updateInfo?.hasUpdate && (
          <Alert
            severity="success"
            sx={{ mb: 2.5 }}
            action={
              <Stack direction="row" spacing={1}>
                <Button color="inherit" size="small" onClick={() => setUpdateOpen(true)}>
                  查看更新说明
                </Button>
                {state.updateInfo.downloadUrl && (
                  <Button
                    color="inherit"
                    size="small"
                    variant="outlined"
                    onClick={() =>
                      window.open(state.updateInfo!.downloadUrl, '_blank', 'noopener,noreferrer')
                    }
                  >
                    下载更新
                  </Button>
                )}
              </Stack>
            }
          >
            发现新版本 <strong>{state.updateInfo.latestVersion}</strong>（当前版本{' '}
            {state.updateInfo.currentVersion}）
          </Alert>
        )}
        {state && state.config.roomId <= 0 && (
          <Alert
            severity="info"
            sx={{ mb: 2.5 }}
            action={
              <Button color="inherit" size="small" onClick={handleOpenSettings}>
                配置房间号
              </Button>
            }
          >
            尚未设置 B 站直播间房间号（ROOM_ID），请点击右侧按钮填写后即可直连直播间弹幕。
          </Alert>
        )}
        <Grid container spacing={2} sx={{ mb: 3 }}>
          <Grid item xs={6} sm={3}>
            <Card>
              <CardContent>
                <Typography variant="body2" color="text.secondary">
                  收到点图请求
                </Typography>
                <Typography variant="h4" sx={{ mt: 0.5 }}>
                  {stats.total}
                </Typography>
              </CardContent>
            </Card>
          </Grid>
          <Grid item xs={6} sm={3}>
            <Card>
              <CardContent>
                <Typography variant="body2" color="text.secondary">
                  已完成 / 已存在
                </Typography>
                <Typography variant="h4" color="success.main" sx={{ mt: 0.5 }}>
                  {stats.completed}
                </Typography>
              </CardContent>
            </Card>
          </Grid>
          <Grid item xs={6} sm={3}>
            <Card>
              <CardContent>
                <Typography variant="body2" color="text.secondary">
                  队列处理中
                </Typography>
                <Typography variant="h4" color="primary.main" sx={{ mt: 0.5 }}>
                  {stats.active}
                </Typography>
              </CardContent>
            </Card>
          </Grid>
          <Grid item xs={6} sm={3}>
            <Card>
              <CardContent>
                <Typography variant="body2" color="text.secondary">
                  下载失败
                </Typography>
                <Typography variant="h4" color="error.main" sx={{ mt: 0.5 }}>
                  {stats.failed}
                </Typography>
              </CardContent>
            </Card>
          </Grid>
        </Grid>

        <Card sx={{ mb: 3 }}>
          <CardContent>
            <Typography variant="subtitle1" fontWeight={500} gutterBottom>
              手动点图 / 测试解析
            </Typography>
            <Box component="form" onSubmit={handleManualSubmit} sx={{ display: 'flex', gap: 1.5 }}>
              <TextField
                fullWidth
                placeholder="输入弹幕格式测试，例如：osu 4274117、osu114514 或 osu.ppy.sh/beatmapsets/2041750#osu/4274117"
                value={testInput}
                onChange={(e) => setTestInput(e.target.value)}
              />
              <Button
                type="submit"
                variant="contained"
                startIcon={<SendIcon />}
                sx={{ whiteSpace: 'nowrap', px: 3 }}
              >
                立即下载
              </Button>
            </Box>
          </CardContent>
        </Card>

        <Paper elevation={2}>
          <Box sx={{ px: 2.5, py: 2, display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
              <CloudDownloadIcon color="primary" />
              <Typography variant="h6">实时弹幕点图记录</Typography>
            </Box>
            <Stack direction="row" spacing={1} alignItems="center">
              {state && (
                <Typography variant="body2" color="text.secondary" sx={{ mr: 0.5 }}>
                  保存目录: {state.config.downloadDir}
                </Typography>
              )}
              {stats.overlayQueue > 0 && (
                <Button
                  size="small"
                  color="primary"
                  startIcon={<DoneAllIcon />}
                  onClick={handleClearQueue}
                >
                  清空排队 ({stats.overlayQueue})
                </Button>
              )}
              {state && state.requests.length > 0 && (
                <Button
                  size="small"
                  color="inherit"
                  startIcon={<DeleteSweepIcon />}
                  onClick={handleClearHistory}
                >
                  清空记录
                </Button>
              )}
            </Stack>
          </Box>
          <Divider />
          <TableContainer>
            <Table size="small">
              <TableHead>
                <TableRow>
                  <TableCell>时间</TableCell>
                  <TableCell>发送者</TableCell>
                  <TableCell>原始弹幕</TableCell>
                  <TableCell>铺面信息</TableCell>
                  <TableCell>镜像源</TableCell>
                  <TableCell>状态</TableCell>
                  <TableCell align="right">操作</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {(!state || state.requests.length === 0) && (
                  <TableRow>
                    <TableCell colSpan={7} align="center" sx={{ py: 5 }}>
                      <Typography color="text.secondary">
                        暂无点图记录，等待直播间弹幕或使用上方输入框测试…
                      </Typography>
                    </TableCell>
                  </TableRow>
                )}
                {state?.requests.map((req: BeatmapRequestRecord) => {
                  const statusMeta = REQUEST_STATUS_META[req.status]
                  const isQueueable = QUEUEABLE_STATUSES.has(req.status)
                  const isPlaying = Boolean(state.playingRequestId && state.playingRequestId === req.id)
                  return (
                    <TableRow key={req.id} hover sx={req.played ? { opacity: 0.62 } : undefined}>
                      <TableCell sx={{ whiteSpace: 'nowrap' }}>
                        {new Date(req.timestamp).toLocaleTimeString()}
                      </TableCell>
                      <TableCell>
                        <Typography variant="body2" fontWeight={500}>
                          {req.username}
                        </Typography>
                        {req.origin > 0 && (
                          <Typography variant="caption" color="text.secondary">
                            房间 {req.origin}
                          </Typography>
                        )}
                      </TableCell>
                      <TableCell sx={{ maxWidth: 220, wordBreak: 'break-all' }}>{req.raw}</TableCell>
                      <TableCell>
                        {req.beatmapsetId ? (
                          <Box>
                            <Typography variant="body2" fontWeight={500}>
                              {req.artist && req.title ? `${req.artist} - ${req.title}` : `Set #${req.beatmapsetId}`}
                            </Typography>
                            <Typography variant="caption" color="text.secondary">
                              sid: {req.beatmapsetId}
                              {req.beatmapId ? ` / bid: ${req.beatmapId}` : ''}
                            </Typography>
                          </Box>
                        ) : (
                          <Typography variant="body2" color="text.secondary">
                            {req.beatmapId ? `bid: ${req.beatmapId}` : '-'}
                          </Typography>
                        )}
                      </TableCell>
                      <TableCell>{req.mirror || '-'}</TableCell>
                      <TableCell>
                        <Stack direction="row" spacing={0.5} alignItems="center">
                          <Tooltip title={req.error || ''}>
                            <Chip size="small" color={statusMeta.color} label={statusMeta.label} />
                          </Tooltip>
                          {isPlaying && <Chip size="small" color="secondary" label="正在游玩" />}
                          {req.played && <Chip size="small" variant="outlined" label="已移出排队" />}
                        </Stack>
                      </TableCell>
                      <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                        {isQueueable && (
                          <Tooltip
                            title={
                              req.played
                                ? '重新加入 OBS 排队悬浮窗'
                                : '标记已游玩并移出 OBS 排队悬浮窗'
                            }
                          >
                            <IconButton
                              size="small"
                              color={req.played ? 'default' : 'success'}
                              onClick={() => handleToggleQueueItem(req.id, !req.played)}
                            >
                              {req.played ? (
                                <ReplayIcon fontSize="small" />
                              ) : (
                                <CheckCircleOutlineIcon fontSize="small" />
                              )}
                            </IconButton>
                          </Tooltip>
                        )}
                        {req.filePath && (
                          <Tooltip title="直接导入到当前运行的 osu!（不使用系统默认打开）">
                            <IconButton
                              size="small"
                              color="primary"
                              onClick={() => handleOpenPath(req.filePath)}
                            >
                              <LaunchIcon fontSize="small" />
                            </IconButton>
                          </Tooltip>
                        )}
                      </TableCell>
                    </TableRow>
                  )
                })}
              </TableBody>
            </Table>
          </TableContainer>
        </Paper>
      </Container>

      <Dialog open={updateOpen} onClose={() => setUpdateOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>版本与更新追踪</DialogTitle>
        <DialogContent dividers>
          <Stack spacing={2} sx={{ mt: 0.5 }}>
            <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap">
              <Chip
                size="small"
                label={`当前版本：${state?.updateInfo?.currentVersion || 'dev'}`}
              />
              {state?.updateInfo?.latestVersion && (
                <Chip
                  size="small"
                  color={state.updateInfo.hasUpdate ? 'success' : 'primary'}
                  label={`最新 Release：${state.updateInfo.latestVersion}`}
                />
              )}
              {state?.updateInfo?.publishedAt && (
                <Typography variant="caption" color="text.secondary">
                  发布于 {new Date(state.updateInfo.publishedAt).toLocaleString()}
                </Typography>
              )}
            </Stack>

            {state?.updateInfo?.error && (
              <Alert severity="warning">{state.updateInfo.error}</Alert>
            )}

            {state?.updateInfo?.hasUpdate ? (
              <Alert severity="success">
                检测到新版本 {state.updateInfo.latestVersion}，可查看下方更新说明并下载替换可执行文件。
              </Alert>
            ) : (
              state?.updateInfo?.latestVersion && (
                <Alert severity="info">当前未检测到更新的版本。</Alert>
              )
            )}

            <Box>
              <Typography variant="subtitle2" gutterBottom>
                更新说明（Release Notes）
              </Typography>
              <Paper
                variant="outlined"
                sx={{
                  p: 1.5,
                  maxHeight: 280,
                  overflowY: 'auto',
                  bgcolor: 'grey.50',
                  whiteSpace: 'pre-wrap',
                  wordBreak: 'break-word',
                  fontSize: 13,
                  lineHeight: 1.6,
                  fontFamily: '"Roboto", "Noto Sans SC", monospace',
                }}
              >
                {state?.updateInfo?.releaseNotes || '暂无更新说明'}
              </Paper>
            </Box>

            <Typography variant="caption" color="text.secondary">
              追踪仓库：{state?.updateInfo?.repoUrl || 'https://github.com/LANqed/bilibili-live-osu-beatmaps-downloader'}
            </Typography>
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button
            onClick={handleCheckUpdate}
            disabled={checkingUpdate || Boolean(state?.updateInfo?.checking)}
          >
            {checkingUpdate || state?.updateInfo?.checking ? '检查中...' : '立即检查更新'}
          </Button>
          {state?.updateInfo?.releaseUrl && (
            <Button
              startIcon={<OpenInNewIcon />}
              onClick={() =>
                window.open(state.updateInfo!.releaseUrl, '_blank', 'noopener,noreferrer')
              }
            >
              Release 页面
            </Button>
          )}
          {state?.updateInfo?.downloadUrl && (
            <Button
              variant="contained"
              onClick={() =>
                window.open(state.updateInfo!.downloadUrl, '_blank', 'noopener,noreferrer')
              }
            >
              下载最新版
            </Button>
          )}
          <Button onClick={() => setUpdateOpen(false)}>关闭</Button>
        </DialogActions>
      </Dialog>

      <Dialog open={obsOpen} onClose={() => setObsOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>OBS 排队悬浮窗（浏览器源）</DialogTitle>
        <DialogContent dividers>
          <Stack spacing={2} sx={{ mt: 0.5 }}>
            <Alert severity="info">
              在 OBS Studio 中添加「浏览器」源，粘贴下方地址即可显示透明背景的实时点图排队列表与点图观众昵称（建议宽度 420、高度 600）。
            </Alert>
            <Box sx={{ display: 'flex', gap: 1 }}>
              <TextField
                label="OBS 浏览器源地址"
                value={obsOverlayUrl}
                InputProps={{ readOnly: true }}
                fullWidth
              />
              <Button
                variant="contained"
                startIcon={<ContentCopyIcon />}
                onClick={handleCopyObsUrl}
                sx={{ whiteSpace: 'nowrap' }}
              >
                复制
              </Button>
            </Box>
            <Grid container spacing={2}>
              <Grid item xs={6}>
                <FormControl fullWidth size="small">
                  <InputLabel>显示模式</InputLabel>
                  <Select
                    label="显示模式"
                    value={obsMode}
                    onChange={(e) => setObsMode(e.target.value as 'queue' | 'downloading' | 'recent')}
                  >
                    <MenuItem value="queue">当前排队列表（推荐）</MenuItem>
                    <MenuItem value="downloading">仅显示下载中</MenuItem>
                    <MenuItem value="recent">最新点图记录</MenuItem>
                  </Select>
                </FormControl>
              </Grid>
              <Grid item xs={6}>
                <FormControl fullWidth size="small">
                  <InputLabel>文字风格</InputLabel>
                  <Select
                    label="文字风格"
                    value={obsTheme}
                    onChange={(e) => setObsTheme(e.target.value as 'dark' | 'light')}
                  >
                    <MenuItem value="dark">浅色文字（推荐）</MenuItem>
                    <MenuItem value="light">深色文字</MenuItem>
                  </Select>
                </FormControl>
              </Grid>
            </Grid>
            <Grid container spacing={2}>
              <Grid item xs={8}>
                <TextField
                  label="悬浮窗标题"
                  value={obsTitle}
                  onChange={(e) => setObsTitle(e.target.value)}
                  fullWidth
                />
              </Grid>
              <Grid item xs={4}>
                <TextField
                  label="最多显示条数"
                  type="number"
                  value={obsMax}
                  onChange={(e) => {
                    const n = Number(e.target.value)
                    setObsMax(Number.isFinite(n) && n >= 1 ? Math.min(50, Math.floor(n)) : 8)
                  }}
                  fullWidth
                />
              </Grid>
            </Grid>
            <FormControlLabel
              control={
                <Switch
                  checked={obsHideEmpty}
                  onChange={(e) => setObsHideEmpty(e.target.checked)}
                />
              }
              label="排队为空时自动隐藏悬浮窗"
            />
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button
            startIcon={<OpenInNewIcon />}
            onClick={() => window.open(obsOverlayUrl, '_blank', 'noopener,noreferrer')}
          >
            浏览器预览
          </Button>
          <Button onClick={() => setObsOpen(false)}>关闭</Button>
        </DialogActions>
      </Dialog>

      <Dialog open={settingsOpen} onClose={() => setSettingsOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>运行配置（保存到 .env）</DialogTitle>
        <DialogContent dividers>
          {draftConfig && (
            <Stack spacing={2} sx={{ mt: 0.5 }}>
              <Grid container spacing={2}>
                <Grid item xs={6}>
                  <TextField
                    label="B 站直播间房间号 (ROOM_ID)"
                    type="number"
                    value={draftConfig.roomId || ''}
                    placeholder="例如：21452505"
                    onChange={(e) =>
                      setDraftConfig({ ...draftConfig, roomId: Number(e.target.value) || 0 })
                    }
                    helperText="支持短号或真实长房间号"
                    fullWidth
                  />
                </Grid>
                <Grid item xs={6}>
                  <TextField
                    label="冷却时间 (ms)"
                    type="number"
                    value={draftConfig.cooldownMs}
                    onChange={(e) =>
                      setDraftConfig({ ...draftConfig, cooldownMs: Number(e.target.value) || 10000 })
                    }
                    helperText="同一铺面集防重复点图间隔"
                    fullWidth
                  />
                </Grid>
              </Grid>
              <TextField
                label="B 站 Cookie / SESSDATA（可选）"
                value={draftConfig.biliCookie}
                onChange={(e) => setDraftConfig({ ...draftConfig, biliCookie: e.target.value })}
                placeholder="留空则游客直连；可粘贴完整 Cookie 或 SESSDATA 值"
                helperText="填写 Cookie 后可显示完整观众用户名并降低触发 B 站风控（-352）的概率"
                fullWidth
              />
              <TextField
                label="铺面保存目录 (DOWNLOAD_DIR)"
                value={draftConfig.downloadDir}
                onChange={(e) => setDraftConfig({ ...draftConfig, downloadDir: e.target.value })}
                fullWidth
              />
              <TextField
                label="osu! Stable 谱面目录 (OSU_SONGS_DIR，留空自动检测)"
                placeholder={state?.osuStatus?.stableSongsDir || '例如：D:\\osu!\\Songs'}
                value={draftConfig.osuSongsDir}
                onChange={(e) => setDraftConfig({ ...draftConfig, osuSongsDir: e.target.value })}
                helperText="当检测到 osu! 未运行且存在 Stable Songs 目录时，自动将 .osz 放入该目录"
                fullWidth
              />
              <TextField
                label="tosu 实时状态接口 (TOSU_URL，留空关闭)"
                placeholder="http://127.0.0.1:24050/json"
                value={draftConfig.tosuUrl}
                onChange={(e) => setDraftConfig({ ...draftConfig, tosuUrl: e.target.value })}
                helperText="连接 tosu 自动识别当前正在游玩的铺面，置顶标出“正在游玩”并在打完或换歌后自动移出排队"
                fullWidth
              />
              <Divider />
              <FormControlLabel
                control={
                  <Switch
                    checked={draftConfig.autoOpen}
                    onChange={(e) => setDraftConfig({ ...draftConfig, autoOpen: e.target.checked })}
                  />
                }
                label="osu! 运行中时自动导入到当前打开的 osu! 版本"
              />
              <FormControlLabel
                control={
                  <Switch
                    checked={draftConfig.noVideo}
                    onChange={(e) => setDraftConfig({ ...draftConfig, noVideo: e.target.checked })}
                  />
                }
                label="优先下载无视频版本 (No-Video)"
              />
              <FormControlLabel
                control={
                  <Switch
                    checked={draftConfig.listenSuperchat}
                    onChange={(e) =>
                      setDraftConfig({ ...draftConfig, listenSuperchat: e.target.checked })
                    }
                  />
                }
                label="同时监听醒目留言 (Super Chat)"
              />
            </Stack>
          )}
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setSettingsOpen(false)}>取消</Button>
          <Button variant="contained" onClick={handleSaveSettings} disabled={saving}>
            {saving ? '保存中...' : '保存并应用'}
          </Button>
        </DialogActions>
      </Dialog>

      <Snackbar
        open={snack.open}
        autoHideDuration={3500}
        onClose={() => setSnack((s) => ({ ...s, open: false }))}
        anchorOrigin={{ vertical: 'bottom', horizontal: 'center' }}
      >
        <Alert
          onClose={() => setSnack((s) => ({ ...s, open: false }))}
          severity={snack.severity}
          variant="filled"
          elevation={6}
        >
          {snack.message}
        </Alert>
      </Snackbar>
    </Box>
  )
}
