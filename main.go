package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
)

// maskStream 流式执行正式脱敏：从 src 逐行读取，脱敏后写入 dst。
func maskStream(dst io.Writer, src io.Reader, rules []*Rule) error {
	w := bufio.NewWriter(dst)
	sc := bufio.NewScanner(src)
	sc.Buffer(make([]byte, 0, 64*1024), maxLineBytes)
	for sc.Scan() {
		masked, _ := MaskLine(sc.Text(), rules)
		if _, err := w.WriteString(masked + "\n"); err != nil {
			return err
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return w.Flush()
}

func main() {
	var (
		addr      = flag.String("addr", ":8080", "HTTP listen address")
		rulesPath = flag.String("rules", "rules.json", "masking rules JSON file")
		logPath   = flag.String("log", "sample.log", "log file to mask / preview")
		outPath   = flag.String("out", "", "if set, run one-shot masking to this file and exit")
	)
	flag.Parse()

	rules, err := LoadRules(*rulesPath)
	if err != nil {
		log.Fatalf("load rules: %v", err)
	}

	if *outPath != "" {
		if err := runMask(*logPath, *outPath, rules); err != nil {
			log.Fatalf("mask: %v", err)
		}
		fmt.Printf("masked %s -> %s\n", *logPath, *outPath)
		return
	}

	token := os.Getenv("PREVIEW_TOKEN")
	if token == "" {
		log.Print("WARN: PREVIEW_TOKEN not set, /preview will reject all requests")
	}

	mux := http.NewServeMux()
	mux.Handle("/preview", &PreviewHandler{LogPath: *logPath, Rules: rules, Token: token})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	log.Printf("log masking service listening on %s", *addr)
	log.Fatal(http.ListenAndServe(*addr, mux))
}

func runMask(logPath, outPath string, rules []*Rule) error {
	in, err := os.Open(logPath)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer out.Close()
	return maskStream(out, in, rules)
}
