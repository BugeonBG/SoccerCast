package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// 조작판을 브라우저 탭이 아니라 프로그램 창 하나로 띄운다.
// 화면 캡처가 되는 크롬이나 엣지를 주소창 없는 창으로 열고, 그 창을 닫으면 프로그램도 끝난다.

const winTitle = "조작판"

func (a *App) windowArgs(u string) []string {
	return []string{
		"--app=" + u, "--user-data-dir=" + a.winDir, "--window-size=1480,1000",
		"--no-first-run", "--no-default-browser-check", "--disable-background-mode", "--hide-crash-restore-bubble", "--disable-sync",
		// 다른 창에 가려져도 점수 읽기가 느려지지 않게 한다
		"--disable-backgrounding-occluded-windows", "--disable-renderer-backgrounding", "--disable-background-timer-throttling",
		"--disable-features=CalculateNativeWinOcclusion,Translate",
	}
}

func (a *App) everSeen() int {
	a.hubMu.Lock()
	defer a.hubMu.Unlock()
	return a.panelEver
}

func (a *App) panelCount() int {
	a.hubMu.Lock()
	defer a.hubMu.Unlock()
	return a.panels
}

// 창을 열고 닫힐 때까지 지켜본다. 창을 못 열면 평소 쓰는 브라우저로 연다.
func (a *App) runWindow(u string) {
	for try := 0; ; try++ {
		exe := findBrowser()
		if exe == "" || try > 3 || os.MkdirAll(a.winDir, 0o700) != nil {
			openBrowser(u)
			return
		}
		cmd := exec.Command(exe, a.windowArgs(u)...)
		if cmd.Start() != nil {
			openBrowser(u)
			return
		}
		a.winMu.Lock()
		a.win = cmd.Process
		a.winMu.Unlock()
		began, ever := time.Now(), a.everSeen()
		err := cmd.Wait()
		a.winMu.Lock()
		a.win = nil
		a.winMu.Unlock()
		if err != nil && time.Since(began) > 10*time.Second && !a.handing.Load() {
			continue // 창이 갑자기 죽었다. 방송 화면은 살려 두고 창만 다시 연다
		}
		// 이미 떠 있던 창에 넘기고 바로 끝난 경우가 있으므로, 조작판이 정말 없는지 본다
		if !a.watchPanel(ever) {
			openBrowser(u)
			return
		}
	}
}

// 조작판이 닫히면 프로그램도 끝낸다. 15초 동안 한 번도 안 열리면 돌아간다
func (a *App) watchPanel(ever int) bool {
	for quiet, seen := 0, false; ; {
		time.Sleep(500 * time.Millisecond)
		if a.panelCount() > 0 || a.handing.Load() { // 새 버전에 자리를 넘기는 동안에는 조작판이 잠깐 끊긴다
			quiet = 0
			continue
		}
		seen = seen || a.everSeen() > ever
		quiet++
		if seen && quiet >= 6 {
			a.quit()
		}
		if !seen && quiet >= 30 {
			return false
		}
	}
}

// 켜 둔 채로 업데이트했을 때: 이전 프로그램이 열어 둔 창을 이어받아 지켜본다
func (a *App) adoptWindow(u string, pid int) {
	if pid > 0 {
		if p, err := os.FindProcess(pid); err == nil {
			a.winMu.Lock()
			a.win = p
			a.winMu.Unlock()
			st, err := p.Wait()
			if err == nil {
				a.winMu.Lock()
				a.win = nil
				a.winMu.Unlock()
				if !st.Success() && !a.handing.Load() {
					a.runWindow(u)
					return
				}
			}
		}
	}
	if !a.watchPanel(0) {
		a.runWindow(u)
	}
}

// 저장하고 끝낸다. 우리가 연 창도 함께 닫는다
func (a *App) quit() {
	a.saveLast()
	a.send("bye", 1)
	go a.linkStop()
	go a.guestLeave()
	time.Sleep(400 * time.Millisecond)
	a.winMu.Lock()
	if a.win != nil {
		a.win.Kill()
	}
	a.winMu.Unlock()
	os.Exit(0)
}

func windowDir(dir string) string {
	if os.Getenv("SOCCERCAST_DIR") == "" {
		if c, err := os.UserCacheDir(); err == nil {
			return filepath.Join(c, map[bool]string{true: dataName(), false: appName}[managerBuild != ""], "window") // 시험용과 본 프로그램이 점수 위치를 함께 쓴다
		}
	}
	return filepath.Join(dir, "window")
}

func fatal(msg string) {
	fmt.Println(msg)
	alertBox(appTitle(), msg)
	os.Exit(1)
}
