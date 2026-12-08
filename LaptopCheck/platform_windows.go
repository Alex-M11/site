//go:build windows

package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

const isDemo = false

const createNoWindow = 0x08000000

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
)

func init() {
	// Українські повідомлення в консолі (змінюється лише кодова сторінка цього вікна).
	kernel32.NewProc("SetConsoleOutputCP").Call(65001)
}

func hiddenAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

func powershellPath() string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	p := filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return "powershell.exe"
}

func encodePS(cmd string) string {
	u := utf16.Encode([]rune(cmd))
	b := make([]byte, len(u)*2)
	for i, v := range u {
		b[i*2] = byte(v)
		b[i*2+1] = byte(v >> 8)
	}
	return base64.StdEncoding.EncodeToString(b)
}

// psCommand готує запуск PowerShell: текст скрипта кладеться в LaptopCheck\tmp на флешці,
// а короткий завантажувач передається через -EncodedCommand (не залежить від ExecutionPolicy).
func psCommand(ctx context.Context, paths *Paths, name string, params map[string]string) (*exec.Cmd, string, error) {
	script, err := buildScript(name, params)
	if err != nil {
		return nil, "", err
	}
	dir := filepath.Join(paths.Tmp, "ps")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, "", err
	}
	file := filepath.Join(dir, fmt.Sprintf("%s-%s.ps1", name, randomHex(4)))
	if err := os.WriteFile(file, []byte(script), 0o644); err != nil {
		return nil, "", err
	}
	boot := fmt.Sprintf("$s=[IO.File]::ReadAllText('%s',[Text.Encoding]::UTF8); & ([ScriptBlock]::Create($s))",
		strings.ReplaceAll(file, "'", "''"))
	cmd := exec.CommandContext(ctx, powershellPath(), "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-EncodedCommand", encodePS(boot))
	cmd.SysProcAttr = hiddenAttr()
	return cmd, file, nil
}

func runScript(ctx context.Context, paths *Paths, name string, params map[string]string) (json.RawMessage, error) {
	cmd, file, err := psCommand(ctx, paths, name, params)
	if err != nil {
		return nil, err
	}
	defer os.Remove(file)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() == context.DeadlineExceeded {
		return nil, fmt.Errorf("перевищено час очікування (%s)", name)
	}
	raw, perr := extractJSON(out)
	if perr != nil {
		if err != nil {
			return nil, fmt.Errorf("PowerShell: %v %s", err, trimErr(stderr.String()))
		}
		return nil, perr
	}
	return raw, nil
}

func trimErr(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

// startSensorProcess запускає цикл опитування датчиків; кожен рядок stdout — JSON.
func startSensorProcess(ctx context.Context, paths *Paths, onLine func([]byte)) error {
	cmd, file, err := psCommand(ctx, paths, "sensors", map[string]string{"parent": fmt.Sprint(os.Getpid())})
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			onLine(sc.Bytes())
		}
		_ = cmd.Wait()
		time.Sleep(200 * time.Millisecond)
		os.Remove(file)
	}()
	return nil
}

func isAdmin() bool {
	r, _, _ := shell32.NewProc("IsUserAnAdmin").Call()
	return r != 0
}

func processAlive(pid int) bool {
	const processQueryLimitedInformation = 0x1000
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == 259 // STILL_ACTIVE
}

// elevate перезапускає програму з правами адміністратора (Windows покаже запит UAC).
func elevate(paths *Paths) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, _ := syscall.UTF16PtrFromString(exe)
	args, _ := syscall.UTF16PtrFromString(fmt.Sprintf("--wait-pid=%d", os.Getpid()))
	dir, _ := syscall.UTF16PtrFromString(paths.ExeDir)
	r, _, _ := shell32.NewProc("ShellExecuteW").Call(0,
		uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)),
		uintptr(unsafe.Pointer(args)), uintptr(unsafe.Pointer(dir)), 1)
	if r <= 32 {
		return fmt.Errorf("перезапуск скасовано або заборонено (код %d)", r)
	}
	return nil
}

// findBrowser шукає Microsoft Edge (є в Windows 10/11) або Google Chrome.
func findBrowser() string {
	var cands []string
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
		base := os.Getenv(env)
		if base == "" {
			continue
		}
		cands = append(cands,
			filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe"),
			filepath.Join(base, "Google", "Chrome", "Application", "chrome.exe"))
	}
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

type UIProcess struct{ cmd *exec.Cmd }

func (u *UIProcess) Wait() { _ = u.cmd.Wait() }
func (u *UIProcess) Kill() {
	if u.cmd.Process != nil {
		_ = u.cmd.Process.Kill()
	}
}

// openUI відкриває інтерфейс в окремому вікні Edge/Chrome з окремим профілем на флешці,
// щоб не змінювати профіль браузера власника ноутбука.
func openUI(url string, paths *Paths) *UIProcess {
	if b := findBrowser(); b != "" {
		profile := filepath.Join(paths.Tmp, "browser-profile")
		cmd := exec.Command(b,
			"--app="+url,
			"--user-data-dir="+profile,
			"--no-first-run",
			"--no-default-browser-check",
			"--disable-sync",
			"--window-size=1440,920",
		)
		if err := cmd.Start(); err == nil {
			return &UIProcess{cmd: cmd}
		}
	}
	cmd := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url)
	_ = cmd.Start()
	return nil
}

// printPDF друкує HTML-звіт у PDF за допомогою Edge/Chrome у фоновому (headless) режимі.
func printPDF(ctx context.Context, paths *Paths, url, pdf string) error {
	b := findBrowser()
	if b == "" {
		return fmt.Errorf("не знайдено Microsoft Edge або Google Chrome")
	}
	profile := filepath.Join(paths.Tmp, "pdf-profile")
	cmd := exec.CommandContext(ctx, b,
		"--headless",
		"--disable-gpu",
		"--no-first-run",
		"--no-default-browser-check",
		"--user-data-dir="+profile,
		"--no-pdf-header-footer",
		"--print-to-pdf="+pdf,
		url,
	)
	cmd.SysProcAttr = hiddenAttr()
	out, err := cmd.CombinedOutput()
	if st, serr := os.Stat(pdf); serr == nil && st.Size() > 0 {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%v %s", err, trimErr(string(out)))
	}
	return fmt.Errorf("PDF не створено")
}

// demoUnplug потрібна лише в демо-режимі.
func demoUnplug(bool) {}
