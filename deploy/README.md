# Deploying the watch loop to the Mac mini

The scheduler is launchd on the always-on M4 Mac mini, polling every 30
minutes. The MacBook stays the dev machine; deploying is copying one binary,
the config, and the database, then loading one plist.

From the repo root on the MacBook (both machines are Apple Silicon, so the
local build runs on the mini as is):

```
go build -o civicwatch ./cmd/civicwatch
MINI=<mini-hostname-or-tailscale-name>
ssh $MINI mkdir -p /Users/rossi/civicwatch
scp civicwatch civicwatch.json data/civicwatch.db $MINI:/Users/rossi/civicwatch/
scp deploy/com.nickrossi.civicwatch.plist $MINI:/Users/rossi/Library/LaunchAgents/
ssh $MINI launchctl load /Users/rossi/Library/LaunchAgents/com.nickrossi.civicwatch.plist
```

Copying the database is optional (the watch loop only needs the config; it
will build its own state), but starting from the backfilled archive means
search works on the mini too.

Check it is running:

```
ssh $MINI launchctl list com.nickrossi.civicwatch
ssh $MINI tail -20 /Users/rossi/civicwatch/watch.log
```

To change the poll interval, edit `StartInterval` (seconds) in the plist,
then `launchctl unload` and `load` it again.

The plist assumes the mini's user is `rossi` with home `/Users/rossi`.
Adjust the paths if not.
