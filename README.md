<div align="center">
  <p>English | <a href="README.zh-CN.md">简体中文</a></p>
  <p>
    <img src="assets/readme-hero.svg" width="100%" alt="pshell — GPU-Native SSH, SFTP, Tunneling, Remote Desktop &amp; Multimodal AI Workbench" />
  </p>
</div>

[Website](https://pshell.app/) · [Docs](https://pshell.app/en/docs/) · [Download](https://pshell.app/en/download/) · [Changelog](https://pshell.app/en/changelog/) · [Docker](docs/docker.md)

**pshell** is a GPU-native, offline-first desktop terminal and remote access workbench for macOS, Windows, and Linux. SSH/Mosh terminals, SFTP file management, port forwarding, VNC/RDP remote desktops, and a multimodal AI assistant share a single lightweight native window without bundling a browser engine or Electron runtime.

## Highlights

- **Native Terminal & Host Vault**: Full PTY terminal with 24-bit color, ligatures, kitty keyboard protocol, Mosh roaming support, SSH jump-host routing, and AES-256-GCM encrypted credential storage backed by the OS keychain.
- **SFTP & Visual Port Forwarding**: Side-by-side SFTP browser, transfer queue, and local/remote/SOCKS5/HTTP CONNECT tunnel manager.
- **RDP & VNC Remote Desktop**: Built-in pure-Go RDP and VNC clients with SSH tunneling, dynamic display scaling, bidirectional clipboard synchronization with automatic keyboard-typing fallback on restricted servers, and real-time client-side **Display Levels** (`0–255` Full, `10–242` Soft, `16–235` Studio Video, `28–218` High Contrast).
- **AI assistant and remote desktop controls**. The built-in assistant helps with terminals and controls RDP or VNC desktops (including IME-safe typing and shortcut isolation for nested `mstsc` jump-host sessions). Local offline desktop OCR runs via Vision on macOS and `Windows.Media.Ocr` on Windows. Approve text or image sharing when needed. The remote machine needs no extra software. See the [OCR guide](https://pshell.app/en/docs/#desktop-ocr) and [changelog](https://pshell.app/en/changelog/).
- **SSH session logs**. Enable automatic terminal text logging per host and find each connection’s log from the Session Logs menu. See the [SSH logging guide](https://pshell.app/en/docs/#ssh-logs).
- **Local storage**. Host settings, credentials, and notes are stored on your device. Use Backup in Settings to export or restore an encrypted file. The app disables cloud settings sync, automatic updates, and external completion catalog downloads.

## Build from Source

Requirements:
- Go `1.26+`
- Platform native SDK (Xcode Command Line Tools on macOS; Win32/D3D11 on Windows; XCB/Vulkan/Pango/Cairo headers on Linux)
- [`viva`](https://github.com/vivaui/viva) CLI for packaging native bundles

```sh
# Clone pshell and check out the Viva revision pinned by CI
git clone https://github.com/aimdotsh/pshell.git
cd pshell
bash scripts/bootstrap.sh

# Run unit tests
go test ./...

# Build release binary
viva build .

# Package native bundle / installer (e.g. pshell.app and .dmg on macOS)
viva package --format app,dmg
```

See the [release guide](docs/release.md) for versioned packages and checksum verification.

## Importing Sessions

Click **Import** in the Hosts sidebar to migrate saved host profiles from OpenSSH (`~/.ssh/config`), Xshell, SecureCRT, FinalShell, Termius, Royal TSX, WindTerm, Tabby, MobaXterm, Devolutions Remote Desktop Manager JSON exports (SSH Shell and RDP sessions), or standard `.rdp` files directly on your local machine—no cloud account is required.

## Safety & Disclaimer

pshell is provided on an **"AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND** under the Apache License 2.0. When enabling the AI assistant or visual remote-desktop automation (`Computer Use`), review risk-gate permissions carefully—automated pointer and keyboard actions execute directly against the connected remote session.

## License & Attribution

pshell is licensed under the [Apache License, Version 2.0](LICENSE).

- Derived from [t8y2/motty](https://github.com/t8y2/motty) (Apache License 2.0). The original Motty name and logo are not used by this project and remain the property of their respective owners.
- Built on the [Viva](https://github.com/vivaui/viva) GPU-native desktop framework (Apache License 2.0).
- The RDP protocol core in `internal/rdpcore/` is a modified fork of [gopher-rdp](https://github.com/bouncyball-git/gopher-rdp) (MIT License).
- See [NOTICE](NOTICE) and [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) for complete copyright and third-party license notices.
