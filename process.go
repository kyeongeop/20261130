package desens

import (
	"bufio"
	"encoding/json"
	"os"
)

// ProcessJob 按任务当前绑定的规则版本处理日志文件。
// 输入为 JSON Lines，逐行脱敏后写入 outputPath，完成后任务标记 Done。
func (s *Service) ProcessJob(jobID, outputPath string) error {
	var target *job
	for _, j := range s.jobs {
		if j.id == jobID {
			target = j
			break
		}
	}
	if target == nil {
		return errString("job not found: " + jobID)
	}
	rs, err := s.store.LoadRuleSet(target.status.Version)
	if err != nil {
		return err
	}
	if err := desensitizeFile(target.inputPath, outputPath, rs); err != nil {
		return err
	}
	target.status.Done = true
	return nil
}

// desensitizeFile 流式读取输入，逐行应用规则并写出。
func desensitizeFile(inputPath, outputPath string, rs RuleSet) error {
	in, err := os.Open(inputPath)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(outputPath)
	if err != nil {
		return err
	}
	defer out.Close()

	w := bufio.NewWriter(out)
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		processed, err := desensitizeLine(line, rs)
		if err != nil {
			return err
		}
		if _, err := w.Write(processed); err != nil {
			return err
		}
		if err := w.WriteByte('\n'); err != nil {
			return err
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return w.Flush()
}

// desensitizeLine 对单行 JSON 日志应用规则。
// 非 JSON 行原样保留，避免丢数据。
func desensitizeLine(line []byte, rs RuleSet) ([]byte, error) {
	var record map[string]interface{}
	if err := json.Unmarshal(line, &record); err != nil {
		return line, nil
	}
	for field, value := range record {
		mode, ok := rs.ruleFor(field)
		if !ok {
			continue
		}
		if mode == ModeDrop {
			delete(record, field)
			continue
		}
		if str, ok := value.(string); ok {
			record[field] = maskValue(mode, str)
		}
	}
	return json.Marshal(record)
}
