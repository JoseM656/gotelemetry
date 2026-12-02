# go!telemetry

Robust monolithic daemon for telemetry and power consumption monitoring designed for Linux servers. Export information about various components using json in stdout, log files, and more.

```json
{"hostname": "MACHINA-GEN-X","version": "v1.1","timestamp": "2026-12-02T18:10:42Z","component": "cpu","interval": 5000,"pretty_interval": "5s","data": {"user": 894203,"nice": 364,"system": 358959,"idle": 14857328,"iowait": 33766,"irq": 93711,"soft_irq": 38773,"steal": 0,"load_1m": 0.65,"load_5m": 1.07,"load_15m": 1.11,"threads": 12,"freq_mhz": 928,"max_freq_mhz": 4600}}
```

```json
# using jq
{
  "hostname": "MACHINA-GEN-X",
  "version": "v1.1",
  "timestamp": "2026-12-02T18:10:42Z",
  "component": "cpu",
  "interval": 5000,
  "pretty_interval": "5s",
  "data": {
    "user": 894203,
    "nice": 364,
    "system": 358959,
    "idle": 14857328,
    "iowait": 33766,
    "irq": 93711,
    "soft_irq": 38773,
    "steal": 0,
    "load_1m": 0.65,
    "load_5m": 1.07,
    "load_15m": 1.11,
    "threads": 12,
    "freq_mhz": 928,
    "max_freq_mhz": 4600
  }
}
```

## Installation

For installation **you can download the releases** or use make:

```bash
git clone <repo-url>
cd gotelemetry
make install
```

If you use NixOS or home-manager you can:

```bash
# For only run
nix run github:JoseM656/gotelemetry

# To install
nix profile install github:JoseM656/gotelemetry

```

## Config

An easy format of configuration in yml:

```yml
general:
    local_timestamp: 
        enabled: false
    pretty_interval_output: 
        enabled: true
output:
    logger:
        enabled: true
        path: "~/Documentos/logs" # put here where do you want .log files
    stdout:
        enabled: false
collectors:
    cpu:
        enabled: true
        interval: 500ms
    ram:
        enabled: true
        interval: 500ms
    swap:
        enabled: true
        interval: 500ms
    storage:
        enabled: false
        interval: 1h
    gpu:
        enabled: true
        interval: 5s
        cards: ["card1"] # Select what slot you want to read (if is empty it will search automatically)
        # Intel cards will need sudo or root.
```

> Use units like ms, s or h.

### Options

- `local_timestamp` add an extra field to the JSON (`"local_timestamp":"2026-11-07T17:36:04-03:00"`) containing the local time, default is in UTC.
- `pretty_interval_output` add an extra field to the JSON (`"pretty_interval":"5s"`) containing the interval in seconds or minutes, not milliseconds.

You can regen the config file using `gotelemetry regen path/that/you/want`

### Config path

For this monolith you can change the `config.yml` path, use a **env variable**:

```env
export GOTELEMETRY_CONFIG_PATH="$HOME/.config/gotelemetry/config.yml"
# Supports "~/"
export GOTELEMETRY_CONFIG_PATH="~/.config/gotelemetry/config.yml"
```

This is useful if you dont want to use sudo, because the default path is `/etc/gotelemetry/config.yml`.

### CLI

On the CLI you can regenerate or select a config file using:

```bash
gotelemtery regen --path ~/.config/gotelemetry/config.yml

# And for running that configuration
gotelemetry --path ~/.config/gotelemetry/config.yml
```

In that way you can have multiple configurations files.

## Usage

```bash
# Normal use
gotelemetry

# ctrl + c for exit.

# options
gotelemetry help
```

---

This project is still ongoing, so further changes may occur. Thanks for your interest! :D
