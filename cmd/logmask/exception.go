package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"strings"

	"logmask/internal/mask"
)

type stringSlice []string

func (s *stringSlice) String() string { return strings.Join(*s, ",") }

func (s *stringSlice) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func runException(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("需要子动作: add 或 list")
	}
	switch args[0] {
	case "add":
		return runExceptionAdd(args[1:])
	case "list":
		return runExceptionList(args[1:])
	default:
		return fmt.Errorf("未知 exception 动作: %s", args[0])
	}
}

func runExceptionAdd(args []string) error {
	fs := flag.NewFlagSet("exception add", flag.ContinueOnError)
	rulesPath, exceptionsPath := commonFlags(fs)
	value := fs.String("value", "", "要保留的具体值（必填），如固定示例邮箱")
	field := fs.String("field", "", "限定字段名（可选）")
	var contexts stringSlice
	fs.Var(&contexts, "context", "周围同级字段，形如 env=test，可重复传入")
	contextText := fs.String("context-text", "", "整行必须包含的上下文文本（可选）")
	note := fs.String("note", "", "备注（可选）")
	if err := fs.Parse(args); err != nil {
		return err
	}

	ctx, err := parseContexts(contexts)
	if err != nil {
		return err
	}
	rules, err := mask.LoadRules(*rulesPath)
	if err != nil {
		return err
	}
	store, err := mask.LoadExceptions(*exceptionsPath)
	if err != nil {
		return err
	}

	exc := mask.Exception{
		Field:       *field,
		Value:       *value,
		Context:     ctx,
		ContextText: *contextText,
		Note:        *note,
	}
	added, err := store.AddException(rules, exc)
	if err != nil {
		return err
	}
	if err := store.Save(*exceptionsPath); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(added, "", "  ")
	fmt.Printf("已加入例外:\n%s\n", data)
	return nil
}

func runExceptionList(args []string) error {
	fs := flag.NewFlagSet("exception list", flag.ContinueOnError)
	_, exceptionsPath := commonFlags(fs)
	status := fs.String("status", "", "按状态过滤: active | invalid | unverified")
	if err := fs.Parse(args); err != nil {
		return err
	}
	store, err := mask.LoadExceptions(*exceptionsPath)
	if err != nil {
		return err
	}
	count := 0
	for _, e := range store.Exceptions {
		if *status != "" && e.Status != *status {
			continue
		}
		data, _ := json.MarshalIndent(e, "", "  ")
		fmt.Println(string(data))
		count++
	}
	fmt.Printf("共 %d 条例外\n", count)
	return nil
}

func parseContexts(items []string) (map[string]string, error) {
	ctx := map[string]string{}
	for _, item := range items {
		parts := strings.SplitN(item, "=", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" {
			return nil, fmt.Errorf("无效 --context: %q，应为 key=value", item)
		}
		ctx[strings.TrimSpace(parts[0])] = parts[1]
	}
	return ctx, nil
}
