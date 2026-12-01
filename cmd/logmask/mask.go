package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"logmask/internal/mask"
)

func runMask(args []string) error {
	fs := flag.NewFlagSet("mask", flag.ContinueOnError)
	rulesPath, exceptionsPath := commonFlags(fs)
	in := fs.String("in", "", "输入日志文件（仓库内）；缺省读 stdin")
	out := fs.String("out", "", "输出文件（仓库内）；缺省写 stdout")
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

	var reader *os.File
	if *in == "" {
		reader = os.Stdin
	} else {
		reader, err = os.Open(*in)
		if err != nil {
			return err
		}
		defer reader.Close()
	}

	var writer *os.File
	if *out == "" {
		writer = os.Stdout
	} else {
		writer, err = os.Create(*out)
		if err != nil {
			return err
		}
		defer writer.Close()
	}

	proc := mask.NewProcessor(rules, store)
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	bw := bufio.NewWriter(writer)
	defer bw.Flush()

	for scanner.Scan() {
		processed, perr := proc.ProcessLine(scanner.Text())
		if perr != nil {
			return perr
		}
		if _, werr := bw.WriteString(processed + "\n"); werr != nil {
			return werr
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}

	summary, _ := json.Marshal(proc.Stats())
	fmt.Fprintf(os.Stderr, "脱敏完成: %s\n", summary)
	return nil
}
