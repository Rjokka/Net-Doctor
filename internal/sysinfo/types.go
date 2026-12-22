package sysinfo

// InterfaceInfo 描述一个本机网络接口。
type InterfaceInfo struct {
	Name         string        `json:"name"`
	Type         string        `json:"type"` // ethernet | wifi | virtual | tun | loopback | other
	Description  string        `json:"description,omitempty"`
	HardwareAddr string        `json:"hardware_addr,omitempty"`
	MTU          int           `json:"mtu,omitempty"`
	Up           bool          `json:"up"`
	SpeedMbps    int           `json:"speed_mbps,omitempty"`
	IPv4         []string      `json:"ipv4,omitempty"`
	IPv6         []string      `json:"ipv6,omitempty"`
	IsVirtual    bool          `json:"is_virtual,omitempty"`
	IsTUN        bool          `json:"is_tun,omitempty"`
	Wireless     *WirelessInfo `json:"wireless,omitempty"`
}

// WirelessInfo 描述 Wi-Fi 接口的信号与协商信息。
type WirelessInfo struct {
	SSID          string `json:"ssid,omitempty"`
	SignalDBm     int    `json:"signal_dbm,omitempty"`
	SignalPct     int    `json:"signal_pct,omitempty"`
	LinkSpeedMbps int    `json:"link_speed_mbps,omitempty"`
	FrequencyMHz  int    `json:"frequency_mhz,omitempty"`
	Band          string `json:"band,omitempty"`
	Standard      string `json:"standard,omitempty"`
}

// DNSInfo 描述系统 DNS 配置。
type DNSInfo struct {
	Servers []string `json:"servers"`
	Source  string   `json:"source,omitempty"`
}

// EnvProxy 是代理环境变量（值中的凭据已脱敏）。
type EnvProxy struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// ProxyInfo 描述只读采集到的代理设置。
type ProxyInfo struct {
	Env           []EnvProxy `json:"env,omitempty"`
	SystemEnabled bool       `json:"system_enabled"`
	HTTPProxy     string     `json:"http_proxy,omitempty"`
	HTTPSProxy    string     `json:"https_proxy,omitempty"`
	NoProxy       string     `json:"no_proxy,omitempty"`
	AutoConfigURL string     `json:"auto_config_url,omitempty"`
	Source        string     `json:"source,omitempty"`
	Notes         []string   `json:"notes,omitempty"`
}

// ProcessConnections 是某个进程持有的 TCP 连接数。
type ProcessConnections struct {
	Name  string `json:"name"`
	PID   int    `json:"pid"`
	Count int    `json:"count"`
}

// ConnectionsInfo 是本机 TCP 连接统计。
type ConnectionsInfo struct {
	Total    int                  `json:"total"`
	States   map[string]int       `json:"states,omitempty"`
	Top      []ProcessConnections `json:"top,omitempty"`
	Degraded bool                 `json:"degraded,omitempty"`
	Note     string               `json:"note,omitempty"`
}

// TracerouteHop 是 traceroute 的一跳结果。
type TracerouteHop struct {
	Hop     int       `json:"hop"`
	Address string    `json:"address,omitempty"`
	RTTMs   []float64 `json:"rtt_ms,omitempty"`
	Timeout bool      `json:"timeout,omitempty"`
}

// TracerouteResult 是简化 traceroute 结果。
type TracerouteResult struct {
	Target string          `json:"target"`
	Hops   []TracerouteHop `json:"hops"`
	Method string          `json:"method,omitempty"`
	Note   string          `json:"note,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// NetworkInfo 汇总本机网络接口、网关、DNS 与代理配置。
type NetworkInfo struct {
	Interfaces []InterfaceInfo `json:"interfaces"`
	Gateway    string          `json:"gateway,omitempty"`
	DNS        DNSInfo         `json:"dns"`
	Proxy      ProxyInfo       `json:"proxy"`
}
