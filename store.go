package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// maxHistoryRuns 限制测试历史条数，防止落盘文件无限增长。
const maxHistoryRuns = 100

// ErrNotFound 表示请求的规则或样本不存在。
var ErrNotFound = errors.New("记录不存在")

// Store 用单个 JSON 文件持久化全部数据，进程内用互斥锁保证串行写入。
type Store struct {
	mu   sync.Mutex
	path string
	data StoreFile
}

// OpenStore 打开数据文件；文件不存在时写入内置种子数据。
func OpenStore(path string) (*Store, error) {
	store := &Store{path: path}
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		store.data = seedData()
		if err := store.persistLocked(); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(raw, &store.data); err != nil {
			return nil, fmt.Errorf("解析数据文件 %s 失败: %w", path, err)
		}
	}
	return store, nil
}

// persistLocked 必须在持有 mu 时调用，先写临时文件再原子重命名。
func (s *Store) persistLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Snapshot 返回数据的深拷贝，调用方可以在锁外安全读取。
func (s *Store) Snapshot() StoreFile {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, _ := json.Marshal(s.data)
	var copyData StoreFile
	_ = json.Unmarshal(raw, &copyData)
	return copyData
}

// GetRule 按 ID 查找规则。
func (s *Store) GetRule(id string) (Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, rule := range s.data.Rules {
		if rule.ID == id {
			return rule, nil
		}
	}
	return Rule{}, ErrNotFound
}

// SaveRule 新建规则或递增版本号更新已有规则，返回保存后的规则。
func (s *Store) SaveRule(in Rule) (Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().Format(time.RFC3339)
	for i := range s.data.Rules {
		if s.data.Rules[i].ID == in.ID {
			in.Version = s.data.Rules[i].Version + 1
			in.UpdatedAt = now
			s.data.Rules[i] = in
			return in, s.persistLocked()
		}
	}
	if in.ID == "" {
		in.ID = fmt.Sprintf("rule-%d", time.Now().UnixNano())
	}
	in.Version = 1
	in.UpdatedAt = now
	s.data.Rules = append(s.data.Rules, in)
	return in, s.persistLocked()
}

// SaveSample 新建或更新样本。
func (s *Store) SaveSample(in Sample) (Sample, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Samples {
		if s.data.Samples[i].ID == in.ID {
			s.data.Samples[i] = in
			return in, s.persistLocked()
		}
	}
	if in.ID == "" {
		in.ID = fmt.Sprintf("sample-%d", time.Now().UnixNano())
	}
	s.data.Samples = append(s.data.Samples, in)
	return in, s.persistLocked()
}

// DeleteSample 删除样本。
func (s *Store) DeleteSample(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, sample := range s.data.Samples {
		if sample.ID == id {
			s.data.Samples = append(s.data.Samples[:i], s.data.Samples[i+1:]...)
			return s.persistLocked()
		}
	}
	return ErrNotFound
}

// AppendRun 记录一次测试运行，历史按时间倒序并截断到 maxHistoryRuns 条。
func (s *Store) AppendRun(run TestRun) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Runs = append([]TestRun{run}, s.data.Runs...)
	if len(s.data.Runs) > maxHistoryRuns {
		s.data.Runs = s.data.Runs[:maxHistoryRuns]
	}
	return s.persistLocked()
}

// GetRun 按 ID 查找历史测试运行。
func (s *Store) GetRun(id string) (TestRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, run := range s.data.Runs {
		if run.ID == id {
			return run, nil
		}
	}
	return TestRun{}, ErrNotFound
}

// seedData 提供开箱即用的两条规则和覆盖三类的样本。
func seedData() StoreFile {
	rules := []Rule{
		{
			ID:        "rule-ssrf",
			Name:      "SSRF 内网地址探测",
			Pattern:   `https?://(127\.0\.0\.1|10\.|192\.168\.|169\.254\.)`,
			Enabled:   true,
			Version:   1,
			UpdatedAt: time.Now().Format(time.RFC3339),
		},
		{
			ID:        "rule-localhost",
			Name:      "localhost 回环引用",
			Pattern:   `https?://localhost\b`,
			Enabled:   true,
			Version:   1,
			UpdatedAt: time.Now().Format(time.RFC3339),
		},
	}
	samples := []Sample{
		{ID: "sample-pos-1", Kind: SamplePositive, Input: "curl http://192.168.1.10/admin", Description: "内网网段正向样本"},
		{ID: "sample-pos-2", Kind: SamplePositive, Input: "GET http://10.0.0.5:8080/", Description: "10 段正向样本"},
		{ID: "sample-neg-1", Kind: SampleNegative, Input: "curl https://example.com/index.html", Description: "公网域名反向样本"},
		{ID: "sample-neg-2", Kind: SampleNegative, Input: "ping 8.8.8.8", Description: "无 URL 反向样本"},
		{ID: "sample-bnd-1", Kind: SampleBoundary, Input: "http://127.0.0.1:80", Description: "回环地址边界样本"},
		{ID: "sample-bnd-2", Kind: SampleBoundary, Input: "http://169.254.169.254/latest/meta-data/", Description: "云元数据地址边界样本"},
	}
	return StoreFile{Rules: rules, Samples: samples, Runs: []TestRun{}}
}

// sortedRules 保证规则顺序稳定（按 ID），便于测试与展示。
func sortedRules(rules []Rule) []Rule {
	out := append([]Rule(nil), rules...)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
