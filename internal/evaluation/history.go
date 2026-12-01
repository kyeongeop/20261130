package evaluation

import (
	"bufio"
	"encoding/json"
	"os"
)

type HistoryRecord struct {
	Run            int      `json:"run"`
	RuleVersion    string   `json:"rule_version"`
	RuleDigest     string   `json:"rule_digest"`
	CaseSetVersion string   `json:"case_set_version"`
	CaseSetDigest  string   `json:"case_set_digest"`
	Summary        Summary  `json:"summary"`
	FailedCaseIDs  []string `json:"failed_case_ids"`
}

func RecordReport(report Report) HistoryRecord {
	failed := make([]string, 0, report.Summary.Failed)
	for _, item := range report.Cases {
		if item.Outcome == OutcomeMissedRedaction || item.Outcome == OutcomeFalseRedaction {
			failed = append(failed, item.ID)
		}
	}

	return HistoryRecord{
		RuleVersion:    report.RuleVersion,
		RuleDigest:     report.RuleDigest,
		CaseSetVersion: report.CaseSetVersion,
		CaseSetDigest:  report.CaseSetDigest,
		Summary:        report.Summary,
		FailedCaseIDs:  failed,
	}
}

// AppendHistory appends one evaluation record and assigns its run number.
func AppendHistory(path string, record HistoryRecord) (HistoryRecord, error) {
	if record.RuleVersion == "" {
		return HistoryRecord{}, evaluationError("history entry requires a rule version")
	}
	if record.RuleDigest == "" {
		return HistoryRecord{}, evaluationError("history entry requires a rule digest")
	}

	existing, err := ReadHistory(path)
	if err != nil {
		return HistoryRecord{}, err
	}
	record.Run = len(existing) + 1

	data, err := json.Marshal(record)
	if err != nil {
		return HistoryRecord{}, err
	}
	data = append(data, '\n')

	if err := os.MkdirAll(parentDir(path), 0o755); err != nil {
		return HistoryRecord{}, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return HistoryRecord{}, err
	}

	writer := bufio.NewWriter(file)
	if _, err := writer.Write(data); err != nil {
		file.Close()
		return HistoryRecord{}, err
	}
	if err := writer.Flush(); err != nil {
		file.Close()
		return HistoryRecord{}, err
	}
	if err := file.Close(); err != nil {
		return HistoryRecord{}, err
	}
	return record, nil
}

func ReadHistory(path string) ([]HistoryRecord, error) {
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return make([]HistoryRecord, 0), nil
		}
		return nil, err
	}
	defer file.Close()

	records := make([]HistoryRecord, 0)
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1024), 1024*1024)
	line := 0
	for scanner.Scan() {
		line++
		data := scanner.Bytes()
		if len(data) == 0 {
			continue
		}

		var record HistoryRecord
		if err := json.Unmarshal(data, &record); err != nil {
			return nil, evaluationError("invalid history entry at line " + decimal(line))
		}
		if record.RuleVersion == "" || record.RuleDigest == "" {
			return nil, evaluationError("history entry without rule binding at line " + decimal(line))
		}
		records = append(records, record)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return records, nil
}

func parentDir(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' {
			if i == 0 {
				return "/"
			}
			return path[:i]
		}
	}
	return "."
}

func decimal(value int) string {
	if value == 0 {
		return "0"
	}
	digits := make([]byte, 0, 20)
	for value > 0 {
		digits = append(digits, byte('0'+value%10))
		value /= 10
	}
	for left, right := 0, len(digits)-1; left < right; left, right = left+1, right-1 {
		digits[left], digits[right] = digits[right], digits[left]
	}
	return string(digits)
}
