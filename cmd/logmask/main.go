package main

import (
	"flag"
	"fmt"
	"os"
)

const (
	defaultRulesPath      = "config/rules.json"
	defaultExceptionsPath = "data/exceptions.json"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd := os.Args[1]
	args := os.Args[2:]

	var err error
	switch cmd {
	case "mask":
		err = runMask(args)
	case "exception":
		err = runException(args)
	case "audit":
		err = runAudit(args)
	case "rules":
		err = runRules(args)
	case "-h", "--help", "help":
		usage()
	default:
		err = fmt.Errorf("未知子命令: %s", cmd)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误:", err)
		os.Exit(1)
	}
}

func usage() {
	text := "logmask — 仓库内日志脱敏服务（仅使用 bufio / encoding/json / os）\n" +
		"\n用法:\n" +
		"  logmask mask --in data/samples/input.log [--out out.log] [--rules ...] [--exceptions ...]\n" +
		"  logmask exception add --value V [--field F] [--context k=v ...] [--context-text T] [--note N]\n" +
		"  logmask exception list [--status active|invalid|unverified]\n" +
		"  logmask audit [--data data/samples/input.log]   规则变化后重新评估旧例外并显示失效项\n" +
		"  logmask rules check                             校验规则文件并打印版本与哈希\n"
	fmt.Fprint(os.Stderr, text)
}

func commonFlags(fs *flag.FlagSet) (*string, *string) {
	rules := fs.String("rules", defaultRulesPath, "规则文件路径（仓库内）")
	exceptions := fs.String("exceptions", defaultExceptionsPath, "例外清单路径（仓库内）")
	return rules, exceptions
}
