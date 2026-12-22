# How to ship a satellite update

This guide shows how to publish a new version of a satellite and roll it out. It
assumes you already have a signed OCM component tarball for the new version and a
working build host (see [the Ubuntu tutorial](./tutorial-run-on-ubuntu.md) for
first-time setup).

A satellite update is two moves: **re-pin the payload** in the package layer, then
**rebuild and switch** on the target.

## Prerequisites

- The new signed component as `<name>-<version>.ctf.tgz` plus its
  `<name>-<version>.ctf.tgz.sha256sum`.
- The public key `satellite.pub.pem` (unchanged across versions unless you rotated keys).

## Step 1 — Drop the new payload into `vendor/`

Place both files next to the old ones:

```
tools/nix/nixpkg/vendor/
├── satellite.pub.pem
├── <name>-<new-version>.ctf.tgz
└── <name>-<new-version>.ctf.tgz.sha256sum
```

> **`git add` the new files.** `vendor/` is git-ignored, and a flake built from the
> git tree cannot see untracked files — the build fails with `path … does not exist`.
> Run `git add -f tools/nix/nixpkg/vendor/<name>-<new-version>.ctf.tgz*` so Nix sees
> them. (The build commands below that use `path:` or stage the working tree copy
> everything in regardless; the rule bites when building a published `git+...` ref.)

Please note: In a production setup, the new satellite would be pulled from some repository and likely will not reside on disk.

## Step 2 — Re-pin the version in `satellite-ctf.nix`

Edit `tools/nix/nixpkg/nix/satellite-ctf.nix`. One `let` block is the single source of
the version — update it, and the pname, component reference, and vendored paths all
follow:

```nix
componentRef = "github.com/.../<name>:<new-version>";   # the signed component:version
ctfTgz        = ../vendor/<name>-<new-version>.ctf.tgz;
sha256sumFile = ../vendor/<name>-<new-version>.ctf.tgz.sha256sum;
version       = "<new-version>";
```

Only the version strings change. `satelliteExecutableName`, `signatureName`, and
`pubKey` stay the same unless the satellite was renamed or the key was rotated.

The `.sha256sum` file is the byte-integrity gate: the build reads it and fails if the
tarball bytes do not match, so there is no separate hash to paste.

That is the whole change for a version bump. Everything downstream — the
signature-verified package, the systemd units, and the NixOS image — consumes this pin.

## Step 3 — Roll it out

Pick the path that matches the target.

### Plain Nix

The portable installer rebuilds the units with the new `/nix/store` paths and
re-points the live symlinks. From `tools/nix/nixpkg`:

```bash
# Build the verified satellite + regenerated systemd units.
nix build .#satellite-systemd -o /tmp/satellite-systemd

# Re-install: refreshes the unit symlinks and restarts the stack in order.
/tmp/satellite-systemd/aos-ctl.sh install
```

`install` is idempotent — re-running it re-links the units at their new store paths,
`daemon-reload`s, `enable --now`s them, and then `try-restart`s them. The `try-restart`
is the step that matters on an update: `daemon-reload` and `enable --now` do not restart
an already-running unit, so without it the live service would keep its old `ExecStart`.
`try-restart` bounces only units already running, so the satellite picks up the new
binary. (On a build host without Nix, build inside the pinned container instead; see
`tools/nix/nixpkg/.mise.toml` and the tutorial.)

Confirm the new version is live:

```bash
systemctl is-active aos-satellite
journalctl -u aos-satellite --no-pager -n 12
```

### NixOS

The image layer (`tools/nix/nixos`) consumes the package layer through its
`aos-nixpkg` input, so re-pinning in Step 2 is enough — the switch closure picks up
the new satellite automatically.

**On the running host** — rebuild and activate the new generation:

```bash
sudo nixos-rebuild switch --flake /path/to/tools/nix/nixos#satellite-host
```

This is the A/B generation switch: activation is atomic, and a bad update rolls back
by booting the previous generation.

**Building the closure or a fresh image off-host** (vendor is git-ignored, so these
stage the working tree; the `.mise.toml` tasks wrap the exact invocations):

```bash
# From tools/nix/nixos — the nixos-rebuild switch closure:
mise run toplevel

# A fresh bootable image (e.g. for re-flashing hardware):
mise run image
```

## Rollback

- **NixOS:** `sudo nixos-rebuild switch --rollback`, or pick the previous generation
  from the bootloader menu.
- **Plain Nix:** re-pin the previous version (Step 2), re-run `aos-ctl.sh install`.
  Keep the old `vendor/` tarball around so the rollback build still resolves.
