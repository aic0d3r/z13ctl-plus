# z13ctl+ — Linux RGB, fan, TDP & undervolt control for the ASUS ROG Flow Z13

<div align="center">

[![Release](https://img.shields.io/github/v/release/aic0d3r/z13ctl-plus)](https://github.com/aic0d3r/z13ctl-plus/releases)
[![AUR](https://img.shields.io/aur/version/z13ctl-plus-bin)](https://aur.archlinux.org/packages/z13ctl-plus-bin)
[![License](https://img.shields.io/badge/license-Apache%202.0-blue.svg)](LICENSE)

[Stack](#the-z13-stack) •
[Install](#install) •
[Quick Start](#quick-start) •
[Documentation](#documentation)

</div>

Manage your **2025 ASUS ROG Flow Z13** (GZ302, AMD Strix Halo) on Linux from one CLI and systemd user daemon:

- RGB keyboard and lightbar effects
- TDP/PPT power limits, Curve Optimizer undervolting, AMD P-State policy, and battery charge limits
- Custom dual-fan curves
- Named presets with AC/battery switching
- Coordinated KDE internal-panel posture, rotation, scale, and refresh rate
- Live CPU, iGPU, NPU, fan, and battery telemetry

`Supported`: 2025 ASUS ROG Flow Z13 (GZ302). `Experimental`: other AMD Strix Halo machines ([compatibility](https://aic0d3r.github.io/z13ctl-plus/ecosystem/#compatibility)). `z13ctl-plus` co-installs alongside [`dahui/z13ctl`](https://github.com/dahui/z13ctl) under its own `z13ctl-plus` command and socket.

<p align="center">
  <img src="docs/assets/drawer-tabs.png" alt="Z13GUI+ drawer showing the Overview, Power, RGB, and Settings tabs" width="820" />
  <br/>
  <em>Z13GUI+ drawer: Overview, Power, RGB, and Settings tabs</em>
</p>

> [!TIP]
> ⭐ **Using `z13ctl-plus` on your Z13?** [Star the repo on GitHub](https://github.com/aic0d3r/z13ctl-plus) to help other Linux Z13 and Strix Halo owners find it.

## The Z13 stack

| Project | Role | Status |
|---|---|---|
| `z13ctl-plus` | Hardware daemon, CLI, display and preset authority | `Core` (this repo) |
| [z13gui-plus](https://github.com/aic0d3r/z13gui-plus) | GTK4 touch overlay drawer for the daemon | `Recommended` |
| [z13-tablet-kit](https://github.com/aic0d3r/z13-tablet-kit) | Posture detection, touchscreen toggle, touch gestures | `Optional` |
| [z13-backlight-quirk](https://github.com/aic0d3r/z13-backlight-quirk) | DKMS quirk (`z13-backlight-quirk-dkms`) for lower minimum brightness | `Optional` |

## Install

```sh
# Arch Linux (AUR)
yay -S z13ctl-plus-bin

# Debian / Ubuntu (download .deb from Releases)
sudo apt install ./z13ctl-plus_*.deb

# Fedora / RHEL (download .rpm from Releases)
sudo dnf install ./z13ctl-plus_*.rpm

# Manual (release tarball)
wget https://github.com/aic0d3r/z13ctl-plus/releases/download/v2.7.1/z13ctl-plus_2.7.1_linux_amd64.tar.gz
tar xzf z13ctl-plus_2.7.1_linux_amd64.tar.gz
sudo install -Dm755 z13ctl-plus /usr/local/bin/z13ctl-plus
sudo z13ctl-plus setup
install -Dm644 contrib/systemd/user/z13ctl-plus.socket ~/.config/systemd/user/z13ctl-plus.socket
install -Dm644 contrib/systemd/user/z13ctl-plus.service ~/.config/systemd/user/z13ctl-plus.service
systemctl --user daemon-reload
```

Enable the user daemon after stopping any other Z13 hardware daemon:

```sh
systemctl --user enable --now z13ctl-plus.socket z13ctl-plus.service
```

> [!NOTE]
> - Packages grant hardware permissions to the `users` group and leave the daemon disabled. If your account is not in `users`, run `sudo usermod -aG users $USER` and log back in.
> - Run only one Z13 hardware daemon at a time (`z13ctl-plus` or upstream `z13ctl`).
> - CPU undervolting requires the [amkillam/ryzen_smu](https://github.com/amkillam/ryzen_smu) fork and `sudo z13ctl-plus setup --undervolt`.
> - Read the [Installation guide](https://aic0d3r.github.io/z13ctl-plus/installation/) for source builds, InputPlumber overrides, v1-to-v2 migration, and uninstall.

## Quick Start

```sh
z13ctl-plus doctor                                                     # verify permissions and daemon health
z13ctl-plus preset restore-recommended                                 # seed AC and battery presets
z13ctl-plus preset policy --enable --ac "Plugged In" --battery "On Battery"
z13ctl-plus status                                                     # show live telemetry and active overrides
```

## Documentation

Read the full documentation at **<https://aic0d3r.github.io/z13ctl-plus>**:

- [Installation](https://aic0d3r.github.io/z13ctl-plus/installation/)
- [Quick Start](https://aic0d3r.github.io/z13ctl-plus/getting-started/)
- [Commands](https://aic0d3r.github.io/z13ctl-plus/commands/)
- [Daemon](https://aic0d3r.github.io/z13ctl-plus/daemon/)
- [API](https://aic0d3r.github.io/z13ctl-plus/api/)
- [Ecosystem & compatibility](https://aic0d3r.github.io/z13ctl-plus/ecosystem/)
- [Contributing](https://aic0d3r.github.io/z13ctl-plus/contributing/)

## Say thanks

If `z13ctl-plus` makes your Z13 nicer to live with on Linux, [star it on GitHub](https://github.com/aic0d3r/z13ctl-plus) or [sponsor the project](https://github.com/sponsors/aic0d3r).

## License

[Apache 2.0](LICENSE)
