export type Severity = 'critical' | 'warn' | 'info'
export type Confidence = 'high' | 'medium' | 'low'
export type Risk = 'low' | 'medium' | 'high'

export interface LatencyTarget {
  name: string
  kind: string
  address: string
  method: string
  sent: number
  received: number
  loss_pct: number
  min_ms: number
  avg_ms: number
  p95_ms: number
  jitter_ms: number
  aborted?: boolean
  error?: string
  note?: string
}

export interface Sample {
  t_ms: number
  mbps: number
}

export interface ThroughputResult {
  connections: number
  bytes: number
  warmup_bytes: number
  elapsed_seconds: number
  mbps: number
  peak_mbps: number
  samples: Sample[]
}

export interface DownloadResult {
  node: string
  chunk_bytes: number
  multi: ThroughputResult
  single?: ThroughputResult
  single_to_multi_ratio?: number
  single_error?: string
}

export interface UploadResult extends ThroughputResult {
  node: string
  chunk_bytes: number
}

export interface Evidence {
  label: string
  value: string
}

export interface Suggestion {
  steps: string[]
  risk: Risk | string
  commands?: string[]
}

export interface Finding {
  id: string
  rule_id: string
  category: string
  hypothesis: string
  severity: Severity
  confidence: Confidence
  evidence: Evidence[]
  metrics?: Record<string, unknown>
  suggestion: Suggestion
}

export interface CheckResult {
  id: string
  title: string
  status: string
  severity: string
  evidence: string[]
  metrics?: Record<string, unknown>
  error?: string
  duration_ms: number
}

export interface BufferbloatResult {
  node?: string
  idle_rtts_ms?: number[]
  loaded_rtts_ms?: number[]
  idle_avg_ms: number
  loaded_avg_ms: number
  delta_ms: number
  idle_loss_pct: number
  loaded_loss_pct: number
  bytes_downloaded: number
  grade: string
  error?: string
  note?: string
}

export interface DiagnosisResult {
  started_at: string
  finished_at: string
  duration_ms: number
  checks: CheckResult[]
  local?: {
    interfaces: {
      name: string
      type: string
      speed_mbps?: number
      ipv4?: string[]
      hardware_addr?: string
      is_virtual?: boolean
      is_tun?: boolean
      wireless?: {
        ssid?: string
        signal_dbm?: number
        signal_pct?: number
        link_speed_mbps?: number
        band?: string
        standard?: string
      }
    }[]
    gateway?: string
    gateway_rtt?: {
      address: string
      method: string
      sent: number
      received: number
      loss_pct: number
      avg_ms: number
      p95_ms: number
      jitter_ms: number
      error?: string
    }
    wired_100m?: boolean
    tun_interfaces?: string[]
    virtual_interfaces?: string[]
  }
  dns?: {
    system_servers: string[]
    source?: string
    failed: number
    slow: number
    inconsistent: number
    domains: {
      domain: string
      category: string
      system_ips?: string[]
      system_duration_ms: number
      system_error?: string
      system_slow?: boolean
      resolvers: {
        name: string
        address: string
        region: string
        duration_ms: number
        ips?: string[]
        error?: string
        slow?: boolean
      }[]
      inconsistent?: boolean
    }[]
  }
  proxy?: {
    detected: boolean
    system_enabled: boolean
    env?: { name: string; value: string }[]
    tun_interfaces?: string[]
    listening_ports?: number[]
    processes?: string[]
  }
  connections?: {
    total: number
    states?: Record<string, number>
    top?: { name: string; pid: number; count: number }[]
    degraded?: boolean
    note?: string
  }
  route?: {
    gateway?: string
    hops: number
    timeout_hops: number
    icmp_blocked?: boolean
    traceroute?: {
      target: string
      method?: string
      hops: { hop: number; address?: string; rtt_ms?: number[]; timeout?: boolean }[]
      note?: string
      error?: string
    }
  }
  bufferbloat?: BufferbloatResult
  public_info?: {
    enabled: boolean
    ip?: string
    org?: string
    country?: string
    city?: string
    error?: string
  }
}

export interface SpeedResult {
  schema_version: number
  started_at: string
  finished_at: string
  node: { name: string; latency_url?: string; download_url?: string; upload_url?: string }
  latency?: { targets: LatencyTarget[]; note?: string }
  download?: DownloadResult
  upload?: UploadResult
  warnings?: string[]
  failures?: string[]
  cancelled?: boolean
}

export interface SubScores {
  connectivity: number
  dns: number
  latency: number
  download: number
  upload: number
  bufferbloat: number
}

export interface ReportSummary {
  score: number
  grade: string
  headline: string
  sub_scores: SubScores
  finding_counts: { critical: number; warn: number; info: number }
}

export interface Report {
  schema_version: number
  id: string
  tool_version: string
  generated_at: string
  started_at: string
  finished_at: string
  duration_ms: number
  summary: ReportSummary
  diagnosis?: DiagnosisResult
  speed?: SpeedResult
  findings: Finding[]
  warnings?: string[]
  failures?: string[]
  cancelled?: boolean
  masked: boolean
  environment: { os: string; arch: string; hostname?: string; tool_version: string }
}

export interface HistorySummary {
  id: string
  started_at: string
  generated_at: string
  score: number
  grade: string
  download_mbps: number
  upload_mbps: number
  public_latency_avg_ms: number
  critical: number
  warn: number
  info: number
  cancelled: boolean
  masked: boolean
}

export interface MetricDelta {
  from: number
  to: number
  delta: number
}

export interface Comparison {
  from_id: string
  to_id: string
  from_time: string
  to_time: string
  score_delta: number
  sub_score_deltas: Record<string, number>
  download_mbps: MetricDelta
  upload_mbps: MetricDelta
  public_latency_ms: MetricDelta
  new_findings: string[]
  resolved_findings: string[]
  persisted_findings: string[]
  summary: string
}

export interface NodeConfig {
  name: string
  latency_url: string
  download_url: string
  upload_url: string
}

export interface Settings {
  nodes: NodeConfig[]
  upload_enabled: boolean
  show_sensitive: boolean
}

export interface ProgressEvent {
  stage: string
  status: string
  message: string
}

export interface DonePayload {
  report?: Report
  cancelled?: boolean
  error?: string
  save_warning?: string
}
