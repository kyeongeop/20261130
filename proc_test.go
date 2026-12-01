package logmask_test

import "os"

// lookPath resolves name against PATH using only os, mirroring exec.LookPath.
func lookPath(name string) string {
	if containsRune(name, os.PathSeparator) {
		return name
	}
	envPath := getenv("PATH")
	start := 0
	for start <= len(envPath) {
		end := start
		for end < len(envPath) && envPath[end] != os.PathListSeparator {
			end++
		}
		dir := envPath[start:end]
		if dir != "" {
			candidate := dir + string(os.PathSeparator) + name
			if file, err := os.Open(candidate); err == nil {
				info, statErr := file.Stat()
				file.Close()
				if statErr == nil && !info.IsDir() {
					return candidate
				}
			}
		}
		if end == len(envPath) {
			break
		}
		start = end + 1
	}
	return name
}

func getenv(key string) string {
	value, _ := os.LookupEnv(key)
	return value
}

func containsRune(s string, ch byte) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == ch {
			return true
		}
	}
	return false
}

// process is a thin wrapper over os.StartProcess so tests can spawn the CLI
// without importing os/exec.
type process struct {
	name string
	argv []string
	dir  string
}

func newProcess(name string, argv []string, dir string) *process {
	return &process{name: name, argv: argv, dir: dir}
}

func (p *process) run(stdin *os.File, stderr *os.File) error {
	attrs := &os.ProcAttr{
		Dir: p.dir,
		Files: []*os.File{
			stdinOrDevNull(stdin),
			os.Stdout,
			stderr,
		},
	}
	proc, err := os.StartProcess(p.name, p.argv, attrs)
	if err != nil {
		return err
	}
	state, err := proc.Wait()
	if err != nil {
		return err
	}
	if !state.Success() {
		return &exitError{code: state.ExitCode()}
	}
	return nil
}

func stdinOrDevNull(stdin *os.File) *os.File {
	if stdin != nil {
		return stdin
	}
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		return os.Stdin
	}
	return devNull
}

type exitError struct{ code int }

func (e *exitError) Error() string {
	return "process exited with non-zero status"
}
