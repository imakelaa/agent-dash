# Development builds (edge)

The [`edge` release](https://github.com/imakelaa/agent-dash/releases/tag/edge)
is rebuilt from `main` after every change that passes CI. Use it to try a fix
or feature before it is released. It may break at any time; for everyday use,
install a [stable release](../README.md#install).

Edge builds are not on Homebrew.

## Download

Archives have fixed names, so these links always give the newest build:

| System                | Archive                                  |
| --------------------- | ---------------------------------------- |
| macOS, Apple Silicon  | `agent-dash_edge_darwin_arm64.tar.gz`    |
| macOS, Intel          | `agent-dash_edge_darwin_amd64.tar.gz`    |
| Linux, x86-64         | `agent-dash_edge_linux_amd64.tar.gz`     |
| Linux, ARM64          | `agent-dash_edge_linux_arm64.tar.gz`     |

For example, on Linux x86-64:

```sh
curl -fLO https://github.com/imakelaa/agent-dash/releases/download/edge/agent-dash_edge_linux_amd64.tar.gz
curl -fLO https://github.com/imakelaa/agent-dash/releases/download/edge/checksums.txt
```

Then check, unpack and install it the same way as a stable release: see
[Install from a downloaded binary](install.md#2-check-unpack-and-install).

## Which build am I running?

`agent-dash --version` on an edge build names the commit it was built from:

```
agent-dash v0.1.1-edge+abc1234
```

That's a development build after `v0.1.0`, from commit `abc1234`. Include it
when you report a bug.

To go back to stable, install a release over it.
