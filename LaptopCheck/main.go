// LaptopCheck Portable — переносна утиліта для перевірки ноутбука перед купівлею.
//
// Програма запускається з USB-флешки, піднімає локальний веб-інтерфейс лише на
// 127.0.0.1 і відкриває його в окремому вікні браузера. Усі звіти й тимчасові
// файли зберігаються поруч з EXE у папці LaptopCheck\.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const appVersion = "1.2.0"

// Paths описує, де програма зберігає свої файли.
type Paths struct {
	ExeDir   string // папка, з якої запущено EXE (зазвичай корінь флешки)
	Data     string // <ExeDir>\LaptopCheck
	Reports  string // <ExeDir>\LaptopCheck\Reports
	Tmp      string // <ExeDir>\LaptopCheck\tmp
	Fallback bool   // true, якщо флешка недоступна для запису й використано %TEMP%
}

func main() {
	waitPID := flag.Int("wait-pid", 0, "дочекатися завершення процесу з цим PID (використовується при перезапуску з правами адміністратора)")
	noBrowser := flag.Bool("no-browser", false, "не відкривати вікно браузера автоматично")
	flag.Parse()

	if *waitPID > 0 {
		deadline := time.Now().Add(15 * time.Second)
		for processAlive(*waitPID) && time.Now().Before(deadline) {
			time.Sleep(200 * time.Millisecond)
		}
	}

	fmt.Println("==============================================================")
	fmt.Println("  LaptopCheck Portable " + appVersion + " — перевірка ноутбука перед купівлею")
	fmt.Println("==============================================================")

	paths, err := preparePaths()
	if err != nil {
		fatal("Не вдалося підготувати робочу папку: " + err.Error())
	}
	if paths.Fallback {
		fmt.Println("УВАГА: папка програми недоступна для запису. Звіти тимчасово зберігаються в:")
		fmt.Println("  " + paths.Data)
	}

	// Якщо програма вже запущена з цієї флешки — просто відкриваємо її вікно.
	if url, ok := existingInstanceURL(paths); ok {
		fmt.Println("Програма вже запущена. Відкриваю її вікно…")
		if !*noBrowser {
			openUI(url, paths)
		}
		time.Sleep(1500 * time.Millisecond)
		return
	}

	token := randomHex(16)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fatal("Не вдалося запустити локальний інтерфейс: " + err.Error())
	}
	port := ln.Addr().(*net.TCPAddr).Port
	url := fmt.Sprintf("http://127.0.0.1:%d/?t=%s", port, token)

	app := NewApp(paths, token, port)
	srv := &http.Server{Handler: app.Routes(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			fmt.Println("Помилка веб-сервера:", err)
		}
	}()
	writeInstanceLock(paths, port, token)

	fmt.Println()
	fmt.Println("Інтерфейс програми: " + url)
	fmt.Println("Звіти зберігаються в: " + paths.Reports)
	fmt.Println()
	fmt.Println("Не закривайте це вікно до завершення перевірки.")
	fmt.Println("Щоб завершити роботу, натисніть «Завершити» в інтерфейсі або закрийте це вікно.")

	var ui *UIProcess
	if !*noBrowser {
		ui = openUI(url, paths)
		if ui == nil {
			fmt.Println("Браузер не вдалося відкрити автоматично. Відкрийте адресу вище вручну.")
		}
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)

	uiClosed := make(chan struct{})
	if ui != nil {
		go func() {
			started := time.Now()
			ui.Wait()
			// Якщо процес браузера завершився одразу, вікно, найімовірніше, передано
			// вже запущеному браузеру — тоді не вважаємо це закриттям програми.
			if time.Since(started) > 10*time.Second {
				close(uiClosed)
			}
		}()
	}

	select {
	case <-sig:
		fmt.Println("Завершення роботи…")
	case <-app.quit:
		fmt.Println("Завершення роботи за запитом користувача…")
	case <-uiClosed:
		fmt.Println("Вікно програми закрито. Завершення роботи…")
	}

	app.Shutdown()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	_ = srv.Shutdown(ctx)
	cancel()
	if ui != nil && !app.keepUI {
		ui.Kill()
	}
	cleanupTmp(paths)
}

func fatal(msg string) {
	fmt.Println("ПОМИЛКА:", msg)
	fmt.Println("Натисніть Enter, щоб закрити вікно.")
	var s string
	_, _ = fmt.Scanln(&s)
	os.Exit(1)
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b)
}

// preparePaths створює LaptopCheck\Reports і LaptopCheck\tmp поруч з EXE.
// Якщо туди не можна писати (флешка захищена від запису), використовується %TEMP%.
func preparePaths() (*Paths, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	p := &Paths{ExeDir: filepath.Dir(exe)}
	try := func(base string) error {
		p.Data = filepath.Join(base, "LaptopCheck")
		p.Reports = filepath.Join(p.Data, "Reports")
		p.Tmp = filepath.Join(p.Data, "tmp")
		for _, d := range []string{p.Data, p.Reports, p.Tmp} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				return err
			}
		}
		probe := filepath.Join(p.Tmp, ".write-test")
		if err := os.WriteFile(probe, []byte("ok"), 0o644); err != nil {
			return err
		}
		return os.Remove(probe)
	}
	if err := try(p.ExeDir); err == nil {
		return p, nil
	}
	p.Fallback = true
	if err := try(os.TempDir()); err != nil {
		return nil, err
	}
	return p, nil
}

func lockPath(p *Paths) string { return filepath.Join(p.Tmp, "instance.lock") }

func writeInstanceLock(p *Paths, port int, token string) {
	content := fmt.Sprintf("%d\n%d\n%s\n", os.Getpid(), port, token)
	_ = os.WriteFile(lockPath(p), []byte(content), 0o600)
}

func existingInstanceURL(p *Paths) (string, bool) {
	b, err := os.ReadFile(lockPath(p))
	if err != nil {
		return "", false
	}
	parts := strings.Fields(string(b))
	if len(parts) != 3 {
		return "", false
	}
	pid, err1 := strconv.Atoi(parts[0])
	port, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || pid == os.Getpid() || !processAlive(pid) {
		return "", false
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/?t=%s", port, parts[2])
	client := http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/api/ping", port))
	if err != nil {
		return "", false
	}
	resp.Body.Close()
	return url, true
}

// cleanupTmp видаляє тимчасові файли програми (профіль браузера, проміжні файли).
// Звіти та файл сесії залишаються.
func cleanupTmp(p *Paths) {
	for i := 0; i < 10; i++ {
		if err := os.RemoveAll(p.Tmp); err == nil {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}
