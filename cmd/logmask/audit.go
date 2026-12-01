package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"logmask/internal/mask"
)

func runAudit(args []string) error {
	fs := flag.NewFlagSet("audit", flag.ContinueOnError)
	rulesPath, exceptionsPath := commonFlags(fs)
	dataPath := fs.String("data", "", "可选：用于上下文复核的日志数据文件")
	if err := fs.Parse(args); err != nil {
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

	var data *os.File
	if *dataPath != "" {
		data, err = os.Open(*dataPath)
		if err != nil {
			return err
		}
		defer data.Close()
	}

	var dataReader io.Reader
	if data != nil {
		dataReader = data
	}
	res, err := store.Reevaluate(rules, dataReader)
	if err != nil {
		return err
	}
	if err := store.Save(*exceptionsPath); err != nil {
		return err
	}

	switch {
	case res.RuleChanged:
		fmt.Println("检测到规则哈希变化，已重新评估全部旧例外。")
	case res.Baseline:
		fmt.Println("首次审计，已按当前规则建立例外基线并完成评估。")
	default:
		fmt.Println("规则未变化，仍按当前规则重新评估例外。")
	}
	fmt.Printf("生效 %d，失效 %d，上下文未验证 %d\n", len(res.Active), len(res.Invalid), len(res.Unverified))

	if len(res.Invalid) > 0 {
		fmt.Println("\n失效项（不会再保留原值）:")
		for _, e := range res.Invalid {
			fmt.Printf("  - %s  value=%q  原因=%s\n", e.ID, e.Value, e.InvalidReason)
		}
	}
	if len(res.Unverified) > 0 {
		fmt.Println("\n上下文未验证项（规则仍覆盖该值，但提供的数据中没有匹配上下文）:")
		for _, e := range res.Unverified {
			fmt.Printf("  - %s  value=%q  原因=%s\n", e.ID, e.Value, e.InvalidReason)
		}
	}
	return nil
}

func runRules(args []string) error {
	fs := flag.NewFlagSet("rules", flag.ContinueOnError)
	rulesPath, _ := commonFlags(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if len(fs.Args()) > 0 && fs.Args()[0] != "check" {
		return fmt.Errorf("未知 rules 动作: %s", fs.Args()[0])
	}
	rules, err := mask.LoadRules(*rulesPath)
	if err != nil {
		return err
	}
	version, _ := rules.VersionAt()
	fmt.Printf("规则文件有效: version=%d hash=%s 字段规则=%d 值规则=%d\n",
		version, rules.Hash(), len(rules.FieldRules), len(rules.ValueRules))
	return nil
}
