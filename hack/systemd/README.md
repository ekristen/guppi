# systemd user units for guppi notify

Copy into `~/.config/systemd/user/`, then `systemctl --user daemon-reload`.

- `guppi-heartbeat@.timer` (+ `.service`): every 5 minutes, `guppi notify heartbeat`
  alerts once if the portfolio's watch hasn't finished a pass in 20 minutes. Useful
  however the watch runs. `systemctl --user enable --now guppi-heartbeat@oss.timer`
- `guppi-watch@.service` (+ `guppi-notify-failure@.service`): the watch itself as a
  service, with `OnFailure` alerting when it exits on an error before it could send
  its own "watch stopped". Only if the watch should run under systemd instead of a
  terminal.

The watch itself already sends "watch stopped: <error>" when it exits on an error;
these cover a crash and a hang.
