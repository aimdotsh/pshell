//go:build windows

// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package ocr

import (
	"bufio"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
)

const Available = true

const (
	winOCRWorkerIdleTTL   = 60 * time.Second
	winOCRFrameTimeout    = 15 * time.Second
	winOCRDefaultConf     = 0.90
	createNoWindowProcess = 0x08000000
)

// winRTWorkerScript 使用系统内置 Windows PowerShell 5.1 (.NET Framework WinRT 投影) 在内存中直接将 BGRA 帧包装为 SoftwareBitmap 并调用本机离线 Windows.Media.Ocr，全程零磁盘临时文件、零网络连接。
const winRTWorkerScript = `
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
Add-Type -AssemblyName System.Runtime.WindowsRuntime
Add-Type -TypeDefinition @'
using System;
using System.Reflection;
using System.Threading.Tasks;

public static class PshellOcrInvoker {
	public static object Unwrap(object x) {
		if (x == null) return null;
		Type t = x.GetType();
		if (t.FullName == "System.Management.Automation.PSObject") {
			PropertyInfo p = t.GetProperty("BaseObject");
			if (p != null) return p.GetValue(x, null);
		}
		return x;
	}
	public static object Call1(MethodInfo m, object target, object a0) {
		return m.Invoke(Unwrap(target), new object[] { Unwrap(a0) });
	}
	public static object Call5(MethodInfo m, object target, object a0, object a1, object a2, object a3, object a4) {
		return m.Invoke(Unwrap(target), new object[] { Unwrap(a0), Unwrap(a1), Unwrap(a2), Unwrap(a3), Unwrap(a4) });
	}
	public static object AwaitResult(MethodInfo asTask, object asyncOp) {
		Task task = (Task)asTask.Invoke(null, new object[] { Unwrap(asyncOp) });
		task.GetAwaiter().GetResult();
		return task.GetType().GetProperty("Result").GetValue(task, null);
	}
	public static string FormatItem(string text, double x, double y, double w, double h) {
		if (text == null) text = "";
		System.Text.StringBuilder sb = new System.Text.StringBuilder(text.Length + 64);
		sb.Append("{\"Text\":\"");
		foreach (char c in text) {
			switch (c) {
				case '\\': sb.Append("\\\\"); break;
				case '"': sb.Append("\\\""); break;
				case '\n': sb.Append("\\n"); break;
				case '\r': sb.Append("\\r"); break;
				case '\t': sb.Append("\\t"); break;
				default:
					if (c < 0x20) sb.AppendFormat("\\u{0:x4}", (int)c);
					else sb.Append(c);
					break;
			}
		}
		sb.AppendFormat(
			System.Globalization.CultureInfo.InvariantCulture,
			"\",\"X\":{0},\"Y\":{1},\"W\":{2},\"H\":{3}}}",
			x, y, w, h
		);
		return sb.ToString();
	}
}
'@

$null = [Windows.Media.Ocr.OcrEngine, Windows.Media.Ocr, ContentType = WindowsRuntime]
$null = [Windows.Media.Ocr.OcrResult, Windows.Media.Ocr, ContentType = WindowsRuntime]
$null = [Windows.Graphics.Imaging.SoftwareBitmap, Windows.Graphics.Imaging, ContentType = WindowsRuntime]
$null = [Windows.Graphics.Imaging.BitmapPixelFormat, Windows.Graphics.Imaging, ContentType = WindowsRuntime]
$null = [Windows.Graphics.Imaging.BitmapAlphaMode, Windows.Graphics.Imaging, ContentType = WindowsRuntime]
$null = [Windows.Storage.Streams.IBuffer, Windows.Storage.Streams, ContentType = WindowsRuntime]

$engine = $null
$avail = [Windows.Media.Ocr.OcrEngine]::AvailableRecognizerLanguages
foreach ($prefix in @('zh-Hans', 'zh-CN', 'zh-Hant')) {
	foreach ($lang in $avail) {
		if ($lang.LanguageTag -like "$prefix*") {
			$engine = [Windows.Media.Ocr.OcrEngine]::TryCreateFromLanguage($lang)
			if ($null -ne $engine) { break }
		}
	}
	if ($null -ne $engine) { break }
}
if ($null -eq $engine) {
	$engine = [Windows.Media.Ocr.OcrEngine]::TryCreateFromUserProfileLanguages()
}
if ($null -eq $engine -and $avail.Count -gt 0) {
	$engine = [Windows.Media.Ocr.OcrEngine]::TryCreateFromLanguage($avail[0])
}
if ($null -eq $engine) {
	[Console]::Out.WriteLine('ERR:Windows.Media.Ocr has no installed recognizer language pack')
	[Console]::Out.Flush()
	exit 1
}

$opTypeName = 'IAsyncOperation' + [char]96 + '1'
$asTaskGeneric = ([System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object {
	$_.Name -eq 'AsTask' -and
	$_.IsGenericMethodDefinition -and
	$_.GetGenericArguments().Count -eq 1 -and
	$_.GetParameters().Count -eq 1 -and
	$_.GetParameters()[0].ParameterType.Name -eq $opTypeName
})[0]
$asTaskOcr = $asTaskGeneric.MakeGenericMethod([Windows.Media.Ocr.OcrResult])
$asBufferMethod = [System.Runtime.InteropServices.WindowsRuntime.WindowsRuntimeBufferExtensions].GetMethod('AsBuffer', [Type[]]@([byte[]]))
$createBmpMethod = ([Windows.Graphics.Imaging.SoftwareBitmap].GetMethods() | Where-Object {
	$_.Name -eq 'CreateCopyFromBuffer' -and $_.GetParameters().Count -eq 5
})[0]
$recognizeMethod = [Windows.Media.Ocr.OcrEngine].GetMethod('RecognizeAsync', [Type[]]@([Windows.Graphics.Imaging.SoftwareBitmap]))
if ($engine -is [psobject]) {
	$engine = $engine.PSObject.BaseObject
}

function Read-Exact($stream, [byte[]]$buffer, [int]$count) {
	$offset = 0
	while ($offset -lt $count) {
		$n = $stream.Read($buffer, $offset, $count - $offset)
		if ($n -le 0) { return $false }
		$offset += $n
	}
	return $true
}

[Console]::Out.WriteLine('READY')
[Console]::Out.Flush()

$stdin = [Console]::OpenStandardInput()
$hdr = New-Object byte[] 8
$buf = $null

while ($true) {
	if (-not (Read-Exact $stdin $hdr 8)) { break }
	$w = [BitConverter]::ToInt32($hdr, 0)
	$h = [BitConverter]::ToInt32($hdr, 4)
	if ($w -le 0 -or $h -le 0) { break }
	$byteLen = $w * $h * 4
	if ($null -eq $buf -or $buf.Length -ne $byteLen) {
		$buf = New-Object byte[] $byteLen
	}
	if (-not (Read-Exact $stdin $buf $byteLen)) { break }

	try {
		$ibuf = [PshellOcrInvoker]::Call1($asBufferMethod, $null, $buf)
		$bmp = [PshellOcrInvoker]::Call5(
			$createBmpMethod,
			$null,
			$ibuf,
			[Windows.Graphics.Imaging.BitmapPixelFormat]::Bgra8,
			[int]$w,
			[int]$h,
			[Windows.Graphics.Imaging.BitmapAlphaMode]::Ignore
		)
		try {
			$asyncOp = [PshellOcrInvoker]::Call1($recognizeMethod, $engine, $bmp)
			$res = [PshellOcrInvoker]::AwaitResult($asTaskOcr, $asyncOp)
		} finally {
			if ($null -ne $bmp) {
				$bmp.Dispose()
			}
		}

		$parts = New-Object System.Collections.Generic.List[string]
		foreach ($line in $res.Lines) {
			if ($null -eq $line.Words -or $line.Words.Count -eq 0) { continue }
			$minX = [double]::PositiveInfinity
			$minY = [double]::PositiveInfinity
			$maxR = 0.0
			$maxB = 0.0
			foreach ($word in $line.Words) {
				$r = $word.BoundingRect
				$rx = [double]$r.X
				$ry = [double]$r.Y
				$rw = [double]$r.Width
				$rh = [double]$r.Height
				if ($rx -lt $minX) { $minX = $rx }
				if ($ry -lt $minY) { $minY = $ry }
				if (($rx + $rw) -gt $maxR) { $maxR = $rx + $rw }
				if (($ry + $rh) -gt $maxB) { $maxB = $ry + $rh }
			}
			if ($maxR -gt $minX -and $maxB -gt $minY) {
				$parts.Add([PshellOcrInvoker]::FormatItem(
					[string]$line.Text,
					$minX,
					$minY,
					($maxR - $minX),
					($maxB - $minY)
				))
			}
		}
		$json = '[' + [string]::Join(',', $parts.ToArray()) + ']'
		[Console]::Out.WriteLine('OK:' + $json)
		[Console]::Out.Flush()
	} catch {
		$msg = ("line $($_.InvocationInfo.ScriptLineNumber): $($_.Exception.Message)" -replace '[\r\n]+', ' ')
		[Console]::Out.WriteLine('ERR:' + $msg)
		[Console]::Out.Flush()
	}
}
`

type winOCRWorker struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
	timer  *time.Timer
}

var (
	winOCRMu     sync.Mutex
	activeWorker *winOCRWorker
)

func closeEngine() {
	winOCRMu.Lock()
	defer winOCRMu.Unlock()
	if activeWorker != nil {
		stopWinOCRWorkerLocked(activeWorker)
	}
}

func recognize(width, height int, pixels []byte) ([]Text, error) {
	winOCRMu.Lock()
	defer winOCRMu.Unlock()

	worker, err := ensureWinOCRWorkerLocked()
	if err != nil {
		return nil, err
	}
	defer scheduleWinOCRWorkerIdleLocked(worker)

	type response struct {
		line string
		err  error
	}
	ch := make(chan response, 1)
	go func(w *winOCRWorker) {
		var hdr [8]byte
		binary.LittleEndian.PutUint32(hdr[0:4], uint32(width))
		binary.LittleEndian.PutUint32(hdr[4:8], uint32(height))
		if _, err := w.stdin.Write(hdr[:]); err != nil {
			ch <- response{err: err}
			return
		}
		if _, err := w.stdin.Write(pixels); err != nil {
			ch <- response{err: err}
			return
		}
		line, err := w.stdout.ReadString('\n')
		ch <- response{line: strings.TrimSpace(line), err: err}
	}(worker)

	timer := time.NewTimer(winOCRFrameTimeout)
	defer timer.Stop()

	var resp response
	select {
	case resp = <-ch:
	case <-timer.C:
		stopWinOCRWorkerLocked(worker)
		return nil, errors.New("Windows Media OCR timed out reading the desktop frame")
	}
	if resp.err != nil {
		stopWinOCRWorkerLocked(worker)
		return nil, fmt.Errorf("Windows Media OCR worker failed: %w", resp.err)
	}
	if after, ok := strings.CutPrefix(resp.line, "ERR:"); ok {
		return nil, errors.New(strings.TrimSpace(after))
	}
	rawJSON, ok := strings.CutPrefix(resp.line, "OK:")
	if !ok {
		stopWinOCRWorkerLocked(worker)
		return nil, errors.New("unexpected Windows Media OCR worker response")
	}

	var observations []struct {
		Text       string
		X, Y, W, H float64
	}
	if err := json.Unmarshal([]byte(rawJSON), &observations); err != nil {
		return nil, err
	}

	frame := image.Rect(0, 0, width, height)
	out := make([]Text, 0, len(observations))
	for _, o := range observations {
		cleaned := compactCJKSpaces(o.Text)
		bounds := image.Rect(
			int(math.Floor(o.X)),
			int(math.Floor(o.Y)),
			int(math.Ceil(o.X+o.W)),
			int(math.Ceil(o.Y+o.H)),
		).Intersect(frame)
		if cleaned != "" && !bounds.Empty() {
			out = append(out, Text{
				Value:      cleaned,
				Bounds:     bounds,
				Confidence: winOCRDefaultConf,
			})
		}
	}
	return out, nil
}

func ensureWinOCRWorkerLocked() (*winOCRWorker, error) {
	if activeWorker != nil {
		if activeWorker.timer != nil {
			activeWorker.timer.Stop()
		}
		return activeWorker, nil
	}

	psPath := windowsPowerShellPath()
	encoded := encodePowerShellUTF16LE(winRTWorkerScript)
	cmd := exec.Command(psPath, "-NoProfile", "-NoLogo", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-EncodedCommand", encoded)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindowProcess,
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("failed to start Windows Media OCR engine: %w", err)
	}

	w := &winOCRWorker{
		cmd:    cmd,
		stdin:  stdin,
		stdout: bufio.NewReaderSize(stdoutPipe, 64<<10),
	}

	readyCh := make(chan error, 1)
	go func() {
		line, err := w.stdout.ReadString('\n')
		if err != nil {
			readyCh <- fmt.Errorf("Windows Media OCR engine exited during startup: %w", err)
			return
		}
		trimmed := strings.TrimSpace(line)
		if after, ok := strings.CutPrefix(trimmed, "ERR:"); ok {
			readyCh <- errors.New(strings.TrimSpace(after))
			return
		}
		if trimmed != "READY" {
			readyCh <- fmt.Errorf("unexpected Windows Media OCR startup output: %q", trimmed)
			return
		}
		readyCh <- nil
	}()

	startupTimer := time.NewTimer(winOCRFrameTimeout)
	defer startupTimer.Stop()
	select {
	case err := <-readyCh:
		if err != nil {
			stopWinOCRWorkerLocked(w)
			return nil, err
		}
	case <-startupTimer.C:
		stopWinOCRWorkerLocked(w)
		return nil, errors.New("Windows Media OCR engine startup timed out")
	}

	activeWorker = w
	return w, nil
}

func scheduleWinOCRWorkerIdleLocked(w *winOCRWorker) {
	if activeWorker != w || w == nil {
		return
	}
	if w.timer != nil {
		w.timer.Stop()
	}
	w.timer = time.AfterFunc(winOCRWorkerIdleTTL, func() {
		winOCRMu.Lock()
		defer winOCRMu.Unlock()
		if activeWorker == w {
			stopWinOCRWorkerLocked(w)
		}
	})
}

func stopWinOCRWorkerLocked(w *winOCRWorker) {
	if w == nil {
		return
	}
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	if activeWorker == w {
		activeWorker = nil
	}
	_ = w.stdin.Close()
	if w.cmd != nil && w.cmd.Process != nil {
		done := make(chan struct{})
		go func(c *exec.Cmd) {
			_ = c.Wait()
			close(done)
		}(w.cmd)
		select {
		case <-done:
		case <-time.After(150 * time.Millisecond):
			_ = w.cmd.Process.Kill()
			<-done
		}
	}
}

func windowsPowerShellPath() string {
	if root := os.Getenv("SystemRoot"); root != "" {
		candidate := filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	if found, err := exec.LookPath("powershell.exe"); err == nil {
		return found
	}
	return "powershell.exe"
}

func encodePowerShellUTF16LE(script string) string {
	u16 := utf16.Encode([]rune(script))
	raw := make([]byte, len(u16)*2)
	for i, code := range u16 {
		binary.LittleEndian.PutUint16(raw[i*2:], code)
	}
	return base64.StdEncoding.EncodeToString(raw)
}
