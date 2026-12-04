# Deploying the watch loop to the Mac mini

The scheduler is launchd on the always-on M4 Mac mini, polling every 30
minutes. The MacBook stays the dev machine; deploying is copying one binary,
the city configs, and the database, then loading one plist.

The working directory matters. `watch -city manor` resolves `cities/`,
`data/`, and `reports/` relative to it, so the layout on the mini has to
mirror the repo:

```
/Users/rossi/civicwatch/
  civicwatch                 the binary
  cities/manor.json          committed config (keywords, developments, money rules)
  cities/manor.local.json    personal config (ntfy topic, home anchor, personal watch entries, db path)
  data/civicwatch.db         the archive
```

`cities/manor.local.json` is gitignored, so it will not arrive with a clone.
Copy it explicitly; without it the loop has no ntfy topic and no home
anchor, and alerts go nowhere.

From the repo root on the MacBook (both machines are Apple Silicon, so the
local build runs on the mini as is):

```
go build -o civicwatch ./cmd/civicwatch
MINI=<mini-hostname-or-tailscale-name>
ssh $MINI mkdir -p /Users/rossi/civicwatch/cities /Users/rossi/civicwatch/data
scp civicwatch $MINI:/Users/rossi/civicwatch/
scp cities/manor.json cities/manor.local.json $MINI:/Users/rossi/civicwatch/cities/
scp data/civicwatch.db $MINI:/Users/rossi/civicwatch/data/
scp deploy/com.nickrossi.civicwatch.plist $MINI:/Users/rossi/Library/LaunchAgents/
ssh $MINI launchctl load /Users/rossi/Library/LaunchAgents/com.nickrossi.civicwatch.plist
```

Copying the database is optional (the watch loop builds its own state), but
starting from the backfilled archive means search works on the mini too, and
it carries the `alerts` table, so the mini will not re-alert on meetings the
laptop already reported.

Before loading the plist, confirm the config resolves and see what would
fire without sending anything:

```
ssh $MINI 'cd /Users/rossi/civicwatch && ./civicwatch watch -city manor -dry-run'
```

Check it is running:

```
ssh $MINI launchctl list com.nickrossi.civicwatch
ssh $MINI tail -20 /Users/rossi/civicwatch/watch.log
```

To change the poll interval, edit `StartInterval` (seconds) in the plist,
then `launchctl unload` and `load` it again.

The plist assumes the mini's user is `rossi` with home `/Users/rossi`.
Adjust the paths if not.

## Note on the legacy config

Earlier versions of this plist ran `watch -config civicwatch.json`, the
single-city config that predates the `cities/` layout. That file has no
`watch` block, so a loop started that way silently ran with only the base
keyword list: no watched developments, no money threshold, no home anchor.
Use `-city manor` instead.
