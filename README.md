# mork

A terminal Markdown reader.

![mork displaying guide.md with shell commands, a table of keyboard shortcuts, a tip, and a status bar showing Top](.github/preview.png)

## Installation

**On Linux**, download and extract the archive for your architecture (amd64 or arm64) from [GitHub Releases](https://github.com/badiwidya/mork/releases). From the extracted directory, install `mork` in a directory on your `PATH`, such as `~/.local/bin`.

```sh
install -Dm755 mork "$HOME/.local/bin/mork"
```

**With Go**, install the latest release and add your Go binary directory (usually `~/go/bin`) to your `PATH`.

```sh
CGO_ENABLE=0 go install github.com/badiwidya/mork/cmd/mork@latest
```

**From source**, run these commands at the repository root.

```sh
CGO_ENABLE=0 go build -o bin/mork ./cmd/mork
./bin/mork
```

## Usage

```sh
mork                    # Open README.md in the current directory
mork README.md
mork docs/              # Open docs/README.md
mork --theme dark guide.md --width 80
git show HEAD:README.md | mork
```

File previews refresh when you save changes. Piped input opens as a snapshot once the pipe closes. Both use an interactive terminal.

Run `mork --help` for all available options.

## Keybindings

| Keys                | Action                                                                 |
| ------------------- | ---------------------------------------------------------------------- |
| `j` / `k`           | Scroll down / up one line                                              |
| `Ctrl+d` / `Ctrl+u` | Scroll down / up half a page                                           |
| `f` / `b`           | Scroll down / up one page                                              |
| `gg` / `G`          | Jump to the start / end                                                |
| `]h` / `[h`         | Jump to the next / previous heading                                    |
| `]c` / `[c`         | Jump to the next / previous code block                                 |
| `h` / `l`           | Go back / forward after following a link                               |
| `/`                 | Search as you type. Press `Enter` to confirm or `Esc` to cancel.       |
| `n` / `N`           | Jump to the next / previous match                                      |
| `t`                 | Toggle the table of contents. Select with `j` / `k` and press `Enter`. |
| `?`                 | Show help                                                              |
| `q`                 | Close help or the table of contents, or quit while reading             |

Click a link to follow it. Move the pointer over the preview or the table of contents to scroll that area with the wheel. Each step scrolls three rows without a click.

## Configuration

Save preferences in `$XDG_CONFIG_HOME/mork/config.toml` (usually `~/.config/mork/config.toml`). Command-line options override the file. Without a file, mork uses these defaults.

```toml
theme = "terminal" # terminal, light, dark
hot_reload = true
images = "auto"    # auto, never, sixel
max_width = 100    # columns, or 0 for full width
```

## License

[MIT](LICENSE)
