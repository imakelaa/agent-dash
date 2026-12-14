# Install from a downloaded binary

For macOS and Linux without Homebrew. On macOS, `brew install
imakelaa/tap/agent-dash` is simpler: see the [README](../README.md#install).

## 1. Download

From the [latest release](https://github.com/imakelaa/agent-dash/releases/latest),
download `checksums.txt` and the archive for your system:

| System                | Archive                                    |
| --------------------- | ------------------------------------------ |
| macOS, Apple Silicon  | `agent-dash_<version>_darwin_arm64.tar.gz` |
| macOS, Intel          | `agent-dash_<version>_darwin_amd64.tar.gz` |
| Linux, x86-64         | `agent-dash_<version>_linux_amd64.tar.gz`  |
| Linux, ARM64          | `agent-dash_<version>_linux_arm64.tar.gz`  |

Not sure which? `uname -sm` prints your system: `Darwin arm64` is Apple
Silicon, `Linux x86_64` is Linux x86-64.

## 2. Check, unpack and install

In the folder you downloaded to:

```sh
# Check the download wasn't corrupted or tampered with.
sha256sum --check --ignore-missing checksums.txt                  # Linux
shasum -a 256 --check --ignore-missing checksums.txt              # macOS

tar -xzf agent-dash_*.tar.gz
sudo install agent-dash /usr/local/bin/     # or any directory on your PATH
agent-dash --version
```

## macOS: "cannot be opened" or "developer cannot be verified"

The binaries are not notarized by Apple, so macOS may block one downloaded in a
browser. Clear the quarantine flag and run it again:

```sh
xattr -d com.apple.quarantine /usr/local/bin/agent-dash
```

Homebrew does this for you.

## Upgrade or uninstall

To upgrade, repeat the steps with the new release. To uninstall:

```sh
sudo rm /usr/local/bin/agent-dash
```

agent-dash also keeps a config file in `~/.config/agent-dash/` and a
diagnostic log in `~/Library/Caches/agent-dash/` (macOS) or
`~/.cache/agent-dash/` (Linux). Delete those folders to remove all its data.
