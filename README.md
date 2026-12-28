# go!telemetry

Robust monolithic daemon for telemetry (memory, temperature, power, etc) monitoring designed for Linux servers. Export information about various components using json in stdout, log files and http.

```json
{
  "hostname": "MACHINA-GEN-X",
  "version": "v1.2",
  "timestamp": "2026-12-26T21:15:41Z",
  "component": "cpu",
  "interval": 5000,
  "pretty_interval": "5s",
  "data": {
    "user": 1504693,
    "nice": 399,
    "system": 302496,
    "idle": 26675155,
    "iowait": 35778,
    "irq": 99651,
    "soft_irq": 42974,
    "steal": 0,
    "load_1m": 0.78,
    "load_5m": 1.22,
    "load_15m": 1.11,
    "threads": 12,
    "freq_mhz": 1160,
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
    port:
        enable: true
        Addr: 127.0.0.1:9180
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
        cards: ["card1"] # Select what slot you want to read (if is empty it will search automatically) Intel cards will need sudo or root.
    # Intel's IGPU will fail. The number of sensors depends on how many are exposed, according to the hardware.
    temperature:
        enabled: true
        interval: 5s
    # This probably will need root or udev rule.
    power: 
        enabled: true
        interval: 5s

```

> Use units like ms, s or h.

### Options

- `local_timestamp` add an extra field to the JSON (`"local_timestamp":"2026-11-07T17:36:04-03:00"`) containing the local time, default is in UTC.
- `pretty_interval_output` add an extra field to the JSON (`"pretty_interval":"5s"`) containing the interval in seconds or minutes, not milliseconds.

**`port` export information using a http server:**

```sh
curl -s [http://127.0.0.1:9180/api/v1/metrics](http://127.0.0.1:9180/api/v1/metrics)
```

> this returns an object containing all collectors (CPU, RAM, swap, GPU, storage, temperature, etc.) using their latest snapshot.

```sh
curl -s "[http://127.0.0.1:9180/api/v1/metrics?component=cpu](http://127.0.0.1:9180/api/v1/metrics?component=cpu)"
```

> It only returns the last JSON of `cpu`.

### Config path

For this monolith you can change the `config.yml` path, use a **env variable**:

```env
export GOTELEMETRY_CONFIG_PATH="$HOME/.config/gotelemetry/config.yml"
# Supports "~/"
export GOTELEMETRY_CONFIG_PATH="~/.config/gotelemetry/config.yml"
```

This is useful if you dont want to use sudo, because the default path is `/etc/gotelemetry/config.yml`.

## CLI

On the CLI you can regenerate or select a config file using:

```bash
gotelemtery regen --path ~/.config/gotelemetry/config.yml

# And for running that configuration
gotelemetry --path ~/.config/gotelemetry/config.yml
```

In that way you can have multiple configurations files. And avoid using env variables.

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
