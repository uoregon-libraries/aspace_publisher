# Running in production

The stack runs under rootless podman, as a systemd *user* service. Something
else has to handle HTTPS and forward requests to it.

*Paths below use `/path/to/aspace_publisher` in place of the real directory.*

## Layout

- `/path/to/aspace_publisher/app`: the git checkout
- `/path/to/aspace_publisher/volumes/reports`: workflow reports
- `/path/to/aspace_publisher/logs`: one log file per service

The job queue's database is in a podman volume, not a host directory.

## First-time setup

As the user who will run the stack, after cloning into `app`:

```bash
mkdir -p /path/to/aspace_publisher/{logs,volumes/reports}
cd /path/to/aspace_publisher/app
cp .env.example .env
chmod 600 .env
cp compose.override.production.example.yaml compose.override.yaml
```

Edit both copies. In `.env`:

- Set the `PUBLIC_*` values to what a browser sees. For
  `https://publisher.example.edu`, that's:

  ```bash
  PUBLIC_SCHEME=https
  PUBLIC_HOST=publisher.example.edu
  PUBLIC_PORT=443
  PUBLIC_PORT_SUFFIX=
  ```

  The port the stack publishes is separate. That's in `compose.override.yaml`.
- Set a real `DB_PASSWORD` before the first start.
- Leave `VERBOSE`, `DEBUG` and `TEST` set to `false`. The first two write
  secrets to the logs.

Then build the images and start the service:

```bash
podman compose build
mkdir -p ~/.config/systemd/user
cp docker/aspace_publisher@.service ~/.config/systemd/user/
systemctl --user daemon-reload
systemctl --user enable --now "aspace_publisher@$(systemd-escape --path "$PWD").service"
```

- The user needs lingering, so the service starts at boot without anybody
  logging in: `sudo loginctl enable-linger <user>`.
- `ssh` in as that user. `systemctl --user` doesn't work after switching users
  with `sudo`.
- If the unit file changes, copy it again and rerun `daemon-reload`.

To check that it works, visit `/version`, then `/test/status/hello`, and look
for `status: hello` in `logs/workers.log`.

## Upgrades

Look at `/riverui/jobs` first, and wait for running jobs to finish. A restart
cuts them off, and River starts them over from the beginning about an hour
later.

```bash
cd /path/to/aspace_publisher/app
git pull
podman compose build
systemctl --user restart "aspace_publisher@$(systemd-escape --path "$PWD").service"
```

Compare `.env.example` with your `.env` for new settings. The stack won't start
if a required one is missing.

## Logs

Read the files directly, or use `podman compose logs`. They need rotating, e.g.,
with `/path/to/aspace_publisher/logrotate.conf`:

```
/path/to/aspace_publisher/logs/*.log {
  daily
  maxsize 100M
  rotate 30
  missingok
  notifempty
  copytruncate
  compress
}
```

And an hourly cron job for the user running the stack:

```
0 * * * * /usr/sbin/logrotate -s /path/to/aspace_publisher/logrotate.status /path/to/aspace_publisher/logrotate.conf
```

Don't also set a podman log size limit. When a file reaches it, podman empties
the file.
