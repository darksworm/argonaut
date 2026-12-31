<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/argonaut_logo_dark.svg">
    <img src="assets/argonaut_logo_light.svg" alt="Argonaut // Argo CD TUI" width="560">
  </picture>
</h1>

<p align="center">
  <strong>Like <a href="https://k9scli.io">k9s</a>, but for Argo CD.</strong>
</p>

<p align="center">
  A keyboard-first terminal UI for Argo CD.<br>
  Browse apps, watch live resource status, sync, diff and roll back without leaving your terminal.
</p>

<div align="center">

[![GitHub Stars](https://img.shields.io/github/stars/darksworm/argonaut?style=flat-square)](https://github.com/darksworm/argonaut/stargazers)
[![Github Downloads](https://img.shields.io/github/downloads/darksworm/argonaut/total?style=flat-square&label=github+downloads)](https://github.com/darksworm/argonaut/releases/latest)
[![Latest Release](https://img.shields.io/github/v/release/darksworm/argonaut?style=flat-square)](https://github.com/darksworm/argonaut/releases/latest)
[![License](https://img.shields.io/github/license/darksworm/argonaut?style=flat-square)](https://github.com/darksworm/argonaut/blob/main/LICENSE)

</div>

<img src="assets/argonaut_demo.gif" alt="Argonaut feature tour: browsing apps, viewing the resource tree and events, diffing, syncing, and rolling back"/>

## 🚀 Install

**Homebrew**

```bash
brew tap darksworm/homebrew-tap
brew install darksworm/tap/argonaut
```

**Install script**

```bash
curl -sSL https://raw.githubusercontent.com/darksworm/argonaut/main/install.sh | sh
```

Then [log in and start it](#-quickstart). Other ways to install:

<details>
  <summary><strong>Install script: pick a version</strong></summary>

The install script detects your operating system and CPU architecture, then downloads the matching binary from the latest release. To install a specific version instead:

```bash
curl -sSL https://raw.githubusercontent.com/darksworm/argonaut/main/install.sh | sh -s -- 2.20.0
```

</details>

<details>
  <summary><strong>AUR (Arch User Repository)</strong></summary>

```bash
yay -S argonaut-bin
```

Or, to track the latest commit on `main` (rebuilt from source on install):

```bash
yay -S argonaut-git
```

</details>

<details>
  <summary><strong>Nix</strong></summary>

With Nix and Flakes enabled, you can install Argonaut from nixpkgs or run it directly from the repository.

**nixpkgs**

Argonaut is available on the `unstable` channel of [nixpkgs](https://search.nixos.org/packages?channel=unstable&query=argonaut&show=argonaut). Install it with:

```bash
nix-env -iA nixos.argonaut
```

On other systems (macOS, non-NixOS Linux):

```bash
nix-env -iA nixpkgs.argonaut
```

Or add it to your `systemPackages`:

```nix
environment.systemPackages = with pkgs; [ argonaut ];
```

**Run directly**

To run Argonaut without installing it, use `nix run`:

```bash
nix run github:darksworm/argonaut
```

**Development shell**

To enter a development shell with Argonaut and its dependencies (such as Go, Delta and the Argo CD CLI), use `nix develop`:

```bash
nix develop github:darksworm/argonaut
```

**Flakes**

If you manage your systems with Flakes, add this input to your Flake:

```nix
inputs = {
  argonaut = {
    url = "github:darksworm/argonaut";
    inputs.nixpkgs.follows = "nixpkgs";
  };
  # ...
}
```

</details>

<details>
  <summary><strong>Docker</strong></summary>

Pull the image:

```bash
docker pull ghcr.io/darksworm/argonaut:latest
```

Run with mounted Argo CD config (as your host user to preserve permissions):

```bash
docker run -it --rm \
  -u $(id -u):$(id -g) \
  -v ~/.config/argocd:/home/appuser/.config/argocd:ro \
  ghcr.io/darksworm/argonaut:latest
```

The container needs access to your Argo CD configuration for authentication. The `:ro` flag mounts it as read-only for security.

</details>

[//]: # (</details>)

[//]: # (<details>)

[//]: # (  <summary><strong>NUR &#40;Nix User Repository&#41;</strong></summary>)

[//]: # ()
[//]: # (```bash)

[//]: # (nix-env -iA nur.repos.darksworm.argonaut)

[//]: # (```)

[//]: # (</details>)

<details>
  <summary><strong>Download a binary</strong></summary>

Download binaries and packages (`.deb`, `.rpm`, `.apk`) from the [**latest release**](https://github.com/darksworm/argonaut/releases/latest).

</details>

## ⚡ Quickstart

```bash
# Log in to your Argo CD server
argocd login

# Start Argonaut
argonaut

# Recommended: coloured side-by-side diffs
brew install git-delta   # or: apt install / dnf install / pacman -S git-delta
```

Argonaut reuses the session from the [Argo CD CLI](https://argo-cd.readthedocs.io/en/stable/cli_installation/), so that needs to be installed. Diffs need `git` and `less`. [Delta](https://dandavison.github.io/delta/installation.html) is optional and makes diffs much easier to read.

An SSO login that has a refresh token is renewed for you, without a prompt. Logins through the Dex that Argo CD ships are not, because Dex 2.46 can [lock up on a refresh](https://github.com/dexidp/dex/issues/5017) and then nobody can log in. When such a session, or any other one, expires, press `Enter` on the login screen. Argonaut runs `argocd` to log you in and then loads your apps again. An SSO login happens in your browser while Argonaut waits; `Esc` cancels it. You type a password into `argocd`; Argonaut never sees or stores it. If your login needs an option that `argocd` does not save, such as `--sso-port`, run `argocd login` yourself.

These keys cover most daily work:

| Key | Action |
|-----|--------|
| `j` / `k` | Move up and down. A count repeats the move: `5j` |
| `gg` / `G` | First and last row. `12G` or `12gg` goes to row 12 |
| `Enter` | Drill down (cluster → namespace → project → app → resources) |
| `Esc` | Go back up, or clear the current filter |
| `/` | Search |
| `:` | Open the command palette |
| `Space` | Select several apps or resources |
| `s` / `d` / `R` | Sync, diff, roll back |
| `Ctrl+S` | Sync policy dialog. `:syncpolicy [app]` opens the same popup |
| `t` | Terminate the running sync of the current app, or of all checked apps. `:terminate [app]` does the same, or stops only the sync of the app you name |
| `Ctrl+D` | Delete the selected app, or the selected resource in the tree |
| `?` | Show every command and key binding |

A command with `[app]` takes `name` or `namespace/name`, for example `:diff team-a/web`. When several apps have the same name, use `namespace/name`.

If an ApplicationSet or a parent app manages the Application, the next reconcile reverts a sync policy change. The demo ApplicationSets set `ignoreApplicationDifferences` on `/spec/syncPolicy/automated` so those edits stay.

## ✨ Highlights

- **Live app list** that updates as Argo CD state changes
- **Scoped navigation**: clusters → namespaces → projects → apps, plus ApplicationSets
- **Sync, sync policy, diff, rollback and delete** with keys or the `:` command palette
- **Resource tree** per app with health and sync status, beside a pane of Kubernetes events and the last sync operation
- **Resource actions**, including Argo Rollouts actions and your own custom actions
- **Diffs** formatted with `delta`, or opened in your own diff tool
- **k9s integration**: press `K` to open a resource in k9s
- **19 built-in themes**, including colorblind-safe and high-contrast ones

## 📸 Screenshots

### Live apps

<img src="assets/argonaut_apps.png" alt="Apps list"/>

### Sync

<img src="assets/argonaut_sync.png" alt="Sync apps"/>

### Live resource tree and events

<img src="assets/argonaut_events.gif" alt="Events and sync status pane following the tree selection"/>

### Diff

<img src="assets/argonaut_diff.png" alt="External diff"/>

### Rollback

<img src="assets/argonaut_rollback.png" alt="Rollback flow"/>

### Delete apps

<img src="assets/argonaut_delete_apps.png" alt="Delete apps"/>

### Execute actions

<img src="assets/argonaut_resource_actions.png" alt="Execute actions modal — dynamically lists actions for the selected resource"/>

### Enjoy colorful themes

<img src="assets/argonaut_themes.gif" alt="Many themes to choose from"/>

### And much more

<img src="assets/argonaut_help.png" alt="the :help command describes all commands"/>

## Advanced Features

### Client certificate authentication

To authenticate with a client certificate, pass the certificate and its key:

```bash
argonaut --client-cert=/path/to/cert --client-cert-key=/path/to/key
```

### Self-signed certificates

If your Argo CD server uses a self-signed certificate, pass the CA certificate that Argonaut should trust:

```bash
argonaut --ca-cert=/path/to/ca.crt
```

The `argocd` CLI does not get this option. To log in from Argonaut, add the CA to the trust store of your system too.

### Port-forward mode

If you cannot reach your Argo CD server directly (for example, it runs in a private cluster), Argonaut can connect through `kubectl port-forward`:

```bash
# Configure the Argo CD CLI for port-forward mode
argocd login --port-forward --port-forward-namespace argocd

# Start Argonaut (automatically detects port-forward mode)
argonaut
```

**Requirements:**

- `kubectl` configured with access to the cluster
- Argo CD server pod running in the target namespace

**Custom namespace:** If Argo CD is installed in a different namespace, set it in your config:

```toml
# ~/.config/argonaut/config.toml
[port_forward]
namespace = "my-argocd-namespace"
```

### Servers without a login

If your Argo CD server asks for no login, for example `argocd admin dashboard`, write the Argo CD CLI config by hand. The context needs no user and no token:

```yaml
# ~/.config/argocd/config
current-context: dashboard
contexts:
  - name: dashboard
    server: localhost:8080
servers:
  - server: localhost:8080
    plain-text: true
```

## ⚙️ Configuration

Argonaut stores its configuration in a TOML file at `~/.config/argonaut/config.toml` (or `$XDG_CONFIG_HOME/argonaut/config.toml`).

You can override the config path with the `ARGONAUT_CONFIG` environment variable.

### Example Configuration

```toml
[appearance]
theme = "tokyo-night"
seasonal_logo = true      # Snow on the logo from 1 December to 6 January

[appearance.overrides]
# Override individual theme colors (hex format)
# accent = "#ff79c6"
# success = "#50fa7b"

[sort]
field = "name"      # name, sync, health
direction = "asc"   # asc, desc

[k9s]
command = "k9s"           # Path to k9s executable
context = ""              # Override Kubernetes context for k9s

[diff]
viewer = ""               # Interactive diff viewer (e.g., "code --diff {left} {right}", "meld {left} {right}")
formatter = ""            # Diff formatter command (e.g., "delta --side-by-side")

[events]
refresh_interval = "10s"  # How often the events/status pane refetches ("0" disables)
auto_open = true          # Open the pane automatically in the resource tree view

[http_timeouts]
request_timeout = "10s"   # Timeout for HTTP requests (increase for large deployments)

[updates]
check_enabled = true      # Set to false to disable the GitHub release-check on startup

# Start in clusters view instead of apps (supports :command syntax)
default_view = "clusters"
```

### Configuration Options

#### `[appearance]`

| Option | Description | Default |
|--------|-------------|---------|
| `theme` | Color theme name (see available themes below) | `tokyo-night` |
| `seasonal_logo` | Show a few still snowflakes on the logo in the header, or 1 star on the small badge, from 1 December to 6 January. Set to `false` to switch them off. | `true` |

**Available themes:**

- **Dark themes**: `catppuccin-mocha`, `dracula`, `gruvbox-dark`, `monokai`, `nord`, `one-dark`, `oxocarbon`, `solarized-dark`, `tokyo-night`, `tokyo-storm`
- **Light themes**: `catppuccin-latte`, `gruvbox-light`, `one-light`, `onehalf-light`, `solarized-light`
- **Accessibility**: `colorblind-safe`, `grayscale-lowchroma`, `high-contrast`
- **Special**: `inherit-terminal` (uses your terminal's ANSI color palette)

You can also change the theme at runtime using the `:theme <name>` command.

#### `[appearance.overrides]`

Override individual theme colors with hex values. Available color keys:

- `accent`, `warning`, `dim`, `success`, `danger`, `progress`, `unknown`, `info`, `text`, `gray`
- `selected_bg`, `cursor_selected_bg`, `cursor_bg`, `border`, `muted_bg`, `shade_bg`, `dark_bg`

#### `[sort]`

| Option | Description | Default |
|--------|-------------|---------|
| `field` | Sort field (`name`, `sync`, `health`) | `name` |
| `direction` | Sort direction (`asc`, `desc`) | `asc` |

You can also change sorting at runtime using the `:sort <field> <direction>` command.

#### `[k9s]`

Integration settings for [k9s](https://k9scli.io), the Kubernetes TUI.

| Option | Description | Default |
|--------|-------------|---------|
| `command` | Path to k9s executable | `k9s` |
| `context` | Override Kubernetes context when launching k9s | (none) |

Press `K` on a resource in the tree view to open it in k9s.

#### `[diff]`

Settings for diff viewing and formatting.

| Option | Description | Default |
|--------|-------------|---------|
| `viewer` | Interactive diff viewer command. Use `{left}` and `{right}` as placeholders for file paths. | (none) |
| `formatter` | Non-interactive diff formatter piped through before display | (none, falls back to `delta` if installed) |
| `delta_hint` | Show a short tip to install delta after a diff, in at most 3 sessions. `:delta-hint on\|off` changes it from the app. | `true` |

**Examples:**

```toml
[diff]
# Use VS Code as diff viewer
viewer = "code --diff {left} {right} --wait"

# Use meld as diff viewer
viewer = "meld {left} {right}"

# Use delta with custom options
formatter = "delta --side-by-side --line-numbers"
```

If no `viewer` is set, Argonaut shows diffs in `less -R`. If no `formatter` is set and [delta](https://dandavison.github.io/delta/) is installed, Argonaut uses delta automatically.

If you use plain diffs and delta is not installed, Argonaut shows a tip in the status bar after a diff closes. The tip shows once per session, in at most 3 sessions. It never shows when you set a `viewer` or `formatter`. To turn it off, run `:delta-hint off` or set `delta_hint = false`. Argonaut counts the sessions in `delta_hint_shown`.

#### `[events]`

Settings for the events/status pane shown next to the resource tree.

| Option | Description | Default |
|--------|-------------|---------|
| `refresh_interval` | How often the pane refetches events and sync status. Use Go duration format (e.g., "30s", "1m"); `"0"` disables auto-refresh. | `"10s"` |
| `auto_open` | Open the pane automatically when the resource tree view opens. Set to `false` to open it on demand with `e`. | `true` |

At runtime, `:events on|off` changes this for the current session. Add `always` (for example, `:events off always`) to save the choice to the config file.

#### `[http_timeouts]`

Settings for HTTP request timeouts. Useful for large deployments with thousands of applications where API responses take longer.

| Option | Description | Default |
|--------|-------------|---------|
| `request_timeout` | Timeout for all HTTP requests to the Argo CD API. Use Go duration format (e.g., "30s", "1m", "90s") | `"10s"` |

**Examples:**

```toml
[http_timeouts]
# For large deployments with thousands of applications
request_timeout = "60s"

# For very large deployments
request_timeout = "2m"
```

> [!NOTE]
> If you get timeout errors when listing applications or resources, increase this value. The timeout applies to all API operations, including sync.

#### `[updates]`

Settings for the automatic update check. On startup, and once per hour after that, Argonaut asks the GitHub Releases API whether a newer version exists. If one does, the status bar shows a `New version available, run :upgrade` hint.

| Option | Description | Default |
|--------|-------------|---------|
| `check_enabled` | Enable the periodic GitHub release check. Set to `false` to disable in air-gapped environments, behind restrictive firewalls, or anywhere outbound traffic to `api.github.com` is unwanted. | `true` |

```toml
[updates]
check_enabled = false
```

#### `default_view`

Configure which view Argonaut starts in. Uses the same syntax as `:commands`, with an optional scope argument to drill down into a specific cluster, namespace, project, or application set.

| Value | Startup view |
| ------- | ------------- |
| `"apps"` | Applications list (default) |
| `"clusters"` | Clusters list |
| `"ns"` | Namespaces list |
| `"proj"` | Projects list |
| `"appsets"` | ApplicationSets list |
| `"cluster production"` | Namespaces scoped to cluster "production" |
| `"ns my-namespace"` | Projects scoped to namespace "my-namespace" |
| `"project myproj"` | Apps scoped to project "myproj" |
| `"appset myset"` | Apps scoped to ApplicationSet "myset" |

All view aliases from `:commands` are supported (e.g., `app`/`apps`/`applications`, `cls`/`cluster`/`clusters`, `ns`/`namespace`/`namespaces`, etc.).

**Examples:**

```toml
# Start in apps view
default_view = "apps"

# Start scoped to a cluster (shows its namespaces)
default_view = "cluster production"

# Start scoped to a namespace (shows its projects)
default_view = "ns my-namespace"
```

#### `[port_forward]`

Settings for port-forward mode (when the Argo CD CLI is configured with `server: port-forward`).

| Option | Description | Default |
|--------|-------------|---------|
| `namespace` | Kubernetes namespace where Argo CD is installed | `argocd` |

## 🤝 Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for guidelines on how to contribute to this project.
