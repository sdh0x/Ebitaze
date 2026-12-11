# ebitaze

A simple maze game built with [Ebitengine](https://ebitengine.org) v2.9.9.

![ebitaze](ebitaze.gif)

> **Disclaimer:** I wrote this over the summer while learning Go and experimenting with Ebitengine. The code has since been cleaned up, but it's still a learning project.

## Features

- Every few seconds the map flashes with inverted colors, revealing a blue line that marks the true path to the exit.
- Boost lets you slip through walls. It started as a bug, but I like it, so it's a feature now.
- The timer starts when you make your first move.

## Controls

| Key           | Action     |
| ------------- | ---------- |
| `Q` / `Left`  | Turn left  |
| `W` / `Up`    | Move forward |
| `E` / `Right` | Turn right |
| `A`           | Boost (one use, no refill) |

## Run

```sh
go run .
```

The `assets/` folder is embedded at build time, so keep its files named and placed exactly as they are in the repo.
