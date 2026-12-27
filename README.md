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
go install github.com/badiwidya/mork/cmd/mork@latest
```

**From source**, run these commands at the repository root.

```sh
go build -o bin/mork ./cmd/mork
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

Run `mork --help` for command-line options. Press `?` while reading to see keyboard shortcuts, or `q` to quit.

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
