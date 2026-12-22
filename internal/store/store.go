// Package store 负责本地历史报告存储与两次结果对比（仅本地 JSON 文件，无云端上传）。
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Rjokka/Net-Doctor/internal/report"
)

var validIDRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,80}$`)

// Store 是本地历史报告存储。
type Store struct {
	dir string
}

// Summary 是历史列表中的摘要信息。
type Summary struct {
	ID                 string    `json:"id"`
	StartedAt          time.Time `json:"started_at"`
	GeneratedAt        time.Time `json:"generated_at"`
	Score              int       `json:"score"`
	Grade              string    `json:"grade"`
	DownloadMbps       float64   `json:"download_mbps"`
	UploadMbps         float64   `json:"upload_mbps"`
	PublicLatencyAvgMs float64   `json:"public_latency_avg_ms"`
	Critical           int       `json:"critical"`
	Warn               int       `json:"warn"`
	Info               int       `json:"info"`
	Cancelled          bool      `json:"cancelled"`
	Masked             bool      `json:"masked"`
}

// MetricDelta 是单个指标的对比结果。
type MetricDelta struct {
	From  float64 `json:"from"`
	To    float64 `json:"to"`
	Delta float64 `json:"delta"`
}

// Comparison 是两次报告的对比结果。
type Comparison struct {
	FromID            string         `json:"from_id"`
	ToID              string         `json:"to_id"`
	FromTime          time.Time      `json:"from_time"`
	ToTime            time.Time      `json:"to_time"`
	ScoreDelta        int            `json:"score_delta"`
	SubScoreDeltas    map[string]int `json:"sub_score_deltas"`
	DownloadMbps      MetricDelta    `json:"download_mbps"`
	UploadMbps        MetricDelta    `json:"upload_mbps"`
	PublicLatencyMs   MetricDelta    `json:"public_latency_ms"`
	NewFindings       []string       `json:"new_findings"`
	ResolvedFindings  []string       `json:"resolved_findings"`
	PersistedFindings []string       `json:"persisted_findings"`
	Summary           string         `json:"summary"`
}

// DefaultDir 返回默认历史存储目录（用户配置目录下的 net-doctor/history）。
func DefaultDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("无法确定用户配置目录: %w", err)
	}
	return filepath.Join(base, "net-doctor", "history"), nil
}

// Default 创建默认历史存储。
func Default() (*Store, error) {
	dir, err := DefaultDir()
	if err != nil {
		return nil, err
	}
	return New(dir)
}

// New 在指定目录创建历史存储（目录不存在时自动创建）。
func New(dir string) (*Store, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("历史存储目录不能为空")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("创建历史目录失败: %w", err)
	}
	return &Store{dir: dir}, nil
}

// Dir 返回存储目录。
func (s *Store) Dir() string { return s.dir }

func (s *Store) pathFor(id string) (string, error) {
	if !validIDRe.MatchString(id) {
		return "", fmt.Errorf("无效的报告 ID %q", id)
	}
	return filepath.Join(s.dir, id+".json"), nil
}

// Save 保存报告（原子写入，权限 0600）。
func (s *Store) Save(r *report.Report) error {
	if r == nil {
		return errors.New("报告为空")
	}
	if r.ID == "" {
		return errors.New("报告缺少 ID")
	}
	path, err := s.pathFor(r.ID)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化报告失败: %w", err)
	}
	tmp, err := os.CreateTemp(s.dir, ".report-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("写入报告失败: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("保存报告失败: %w", err)
	}
	return nil
}

// Get 读取指定 ID 的报告。
func (s *Store) Get(id string) (*report.Report, error) {
	path, err := s.pathFor(id)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("报告 %s 不存在", id)
		}
		return nil, fmt.Errorf("读取报告失败: %w", err)
	}
	var r report.Report
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("解析报告 %s 失败: %w", id, err)
	}
	if r.ID == "" {
		r.ID = id
	}
	return &r, nil
}

// Delete 删除指定 ID 的报告。
func (s *Store) Delete(id string) error {
	path, err := s.pathFor(id)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("报告 %s 不存在", id)
		}
		return err
	}
	return nil
}

// List 列出全部历史摘要（按开始时间倒序；损坏文件会被跳过）。
func (s *Store) List() ([]Summary, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("读取历史目录失败: %w", err)
	}
	out := make([]Summary, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		r, err := s.Get(id)
		if err != nil {
			continue
		}
		out = append(out, Summarize(r))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].StartedAt.Equal(out[j].StartedAt) {
			return out[i].StartedAt.After(out[j].StartedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

// Summarize 从报告生成历史摘要。
func Summarize(r *report.Report) Summary {
	s := Summary{
		ID:          r.ID,
		StartedAt:   r.StartedAt,
		GeneratedAt: r.GeneratedAt,
		Score:       r.Summary.Score,
		Grade:       r.Summary.Grade,
		Critical:    r.Summary.Counts.Critical,
		Warn:        r.Summary.Counts.Warn,
		Info:        r.Summary.Counts.Info,
		Cancelled:   r.Cancelled,
		Masked:      r.Masked,
	}
	if r.Speed != nil {
		if r.Speed.Download != nil {
			s.DownloadMbps = r.Speed.Download.Multi.Mbps
		}
		if r.Speed.Upload != nil {
			s.UploadMbps = r.Speed.Upload.Mbps
		}
		s.PublicLatencyAvgMs = publicLatencyAvg(r)
	}
	return s
}

func publicLatencyAvg(r *report.Report) float64 {
	if r == nil || r.Speed == nil || r.Speed.Latency == nil {
		return 0
	}
	for _, t := range r.Speed.Latency.Targets {
		if t.Kind == "public" {
			return t.AvgMs
		}
	}
	return 0
}

func downloadMbps(r *report.Report) float64 {
	if r == nil || r.Speed == nil || r.Speed.Download == nil {
		return 0
	}
	return r.Speed.Download.Multi.Mbps
}

func uploadMbps(r *report.Report) float64 {
	if r == nil || r.Speed == nil || r.Speed.Upload == nil {
		return 0
	}
	return r.Speed.Upload.Mbps
}

// Compare 对比两次报告（from 为较早/基线，to 为较新），返回指标变化与结论增删。
func Compare(from, to *report.Report) Comparison {
	c := Comparison{
		FromID:            from.ID,
		ToID:              to.ID,
		FromTime:          from.StartedAt,
		ToTime:            to.StartedAt,
		SubScoreDeltas:    map[string]int{},
		NewFindings:       []string{},
		ResolvedFindings:  []string{},
		PersistedFindings: []string{},
	}
	c.ScoreDelta = to.Summary.Score - from.Summary.Score
	c.SubScoreDeltas = map[string]int{
		"connectivity": to.Summary.SubScores.Connectivity - from.Summary.SubScores.Connectivity,
		"dns":          to.Summary.SubScores.DNS - from.Summary.SubScores.DNS,
		"latency":      to.Summary.SubScores.Latency - from.Summary.SubScores.Latency,
		"download":     to.Summary.SubScores.Download - from.Summary.SubScores.Download,
		"upload":       to.Summary.SubScores.Upload - from.Summary.SubScores.Upload,
		"bufferbloat":  to.Summary.SubScores.Bufferbloat - from.Summary.SubScores.Bufferbloat,
	}
	c.DownloadMbps = metricDelta(downloadMbps(from), downloadMbps(to))
	c.UploadMbps = metricDelta(uploadMbps(from), uploadMbps(to))
	c.PublicLatencyMs = metricDelta(publicLatencyAvg(from), publicLatencyAvg(to))

	fromRules := map[string]bool{}
	for _, f := range from.Findings {
		fromRules[f.RuleID] = true
	}
	toRules := map[string]bool{}
	for _, f := range to.Findings {
		toRules[f.RuleID] = true
	}
	for rule := range toRules {
		if fromRules[rule] {
			c.PersistedFindings = append(c.PersistedFindings, rule)
		} else {
			c.NewFindings = append(c.NewFindings, rule)
		}
	}
	for rule := range fromRules {
		if !toRules[rule] {
			c.ResolvedFindings = append(c.ResolvedFindings, rule)
		}
	}
	sort.Strings(c.NewFindings)
	sort.Strings(c.ResolvedFindings)
	sort.Strings(c.PersistedFindings)

	var parts []string
	parts = append(parts, fmt.Sprintf("总分 %+d（%d → %d）", c.ScoreDelta, from.Summary.Score, to.Summary.Score))
	if c.DownloadMbps.From > 0 || c.DownloadMbps.To > 0 {
		parts = append(parts, fmt.Sprintf("下载 %+.2f Mbps", c.DownloadMbps.Delta))
	}
	if c.UploadMbps.From > 0 || c.UploadMbps.To > 0 {
		parts = append(parts, fmt.Sprintf("上传 %+.2f Mbps", c.UploadMbps.Delta))
	}
	if c.PublicLatencyMs.From > 0 || c.PublicLatencyMs.To > 0 {
		parts = append(parts, fmt.Sprintf("公网延迟 %+.2f ms", c.PublicLatencyMs.Delta))
	}
	parts = append(parts, fmt.Sprintf("新增 %d 项结论，已解决 %d 项", len(c.NewFindings), len(c.ResolvedFindings)))
	c.Summary = strings.Join(parts, "；")
	return c
}

func metricDelta(from, to float64) MetricDelta {
	return MetricDelta{From: from, To: to, Delta: to - from}
}
