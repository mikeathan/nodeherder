# Device history

Open a device's History tab or choose **View full history** from an entity dialog. The dialog
link keeps the selected entity, ahead of a saved preference. History stays device-scoped. For
household-wide electricity, open Home → Power (`/groupdashboard?lens=power`): it reads the same
per-device history series for gauge, consumption and sensor-history charts without changing the
device-scoped History view. On phones,
use the header hamburger drawer for Home, Devices, Automations, Assistant and all other destinations;
there is no bottom navigation strip.

Choose an entity and a period using the selectors, including Today, Yesterday or a Custom window of at most
31 elapsed days. Each device remembers its period and entity in browser storage; Custom also
remembers its validated bounds. Invalid saved bounds fall back to 24h. Calendar boundaries and
labels follow the browser's named time zone, including daylight-saving changes.

Numeric charts support mouse drag to select a range, wheel/pinch zoom, and a one-finger readout.
Zoom, pan and reset buttons are under **Chart tools** below the plot on phones, and inline on wider screens. Focus the chart and use `+`, `-`, arrows and `0` for the
same operations. Zoom only changes the visible portion of the loaded window; it sends no new
history query or device command. Missing values remain gaps; the end marker is an actual sample.

Long ranges use persisted 1-minute or 1-hour buckets (raw up to 6 hours, 1-minute to 48 hours,
1-hour beyond) so a 30-day chart stays bounded instead of returning a partial series. Aggregated
charts draw the bucket average as the line with a minimum–maximum band and label the resolution;
charts above 5,000 aggregated buckets are decimated while retaining the global extrema, so very
long explicit 1-minute ranges may reduce intermediate band detail;
each point also carries its contributing sample count. The newest incomplete bucket is omitted
until it closes; no missing bucket is drawn as zero. Energy counters use each bucket's last
reading, because their average is not a counter value.

**Statistics** is available for numeric readings except energy counters. A floating range bar shows
each day’s minimum–maximum, with an average circle and last-value diamond identified by a legend.
The measured-value range is weighted by the bucket sample counts when history is aggregated; the
measured-value axis fits the readings and the accessible table reports the sample count. Raw
samples are converted to the displayed unit before aggregation. Rollup buckets are aggregated in
native sensor units; their converted mean and extrema are therefore an approximation for
nonlinear units such as colour-temperature mired → kelvin. Daily statistics assign an aggregate
bucket to the hub day containing its start; in zones whose UTC offset is not a multiple of the
bucket width, a bucket crossing midnight is counted with the earlier day. Edge days are labelled
partial days. An
empty day starting exactly at the selected end is omitted; a real inclusive-end sample remains in
its own day, labelled “end-boundary sample”. Binary entities keep state durations; events retain
repeated reports; energy keeps its observed-consumption summary.

**Export CSV** uses the selected period, including data outside a zoomed view. Raw history exports
`timestamp,value,unit`; aggregated history exports
`bucket_start,average,min,max,last,samples,unit`; Statistics exports
`bucket_start,bucket_end,min,average,max,last,samples,unit` in the displayed unit. ISO timestamps
use UTC (`Z`); missing values have empty cells. Spreadsheet formula-like text is escaped.

A capped response labels the actual covered sample window and warns that newer samples may be
missing. Export is disabled. **Narrow this range** changes to a Custom window only when selected.
Loading, empty and failure messages remain explicit; refreshing retries a read, never a command.

The phone sheet has Close and Escape fallbacks. A downward drag greater than 120px on its header
dismisses it when content is at the top and reduced motion is off. Its controls and mobile
navigation respect safe-area insets. The web manifest is optional; no offline service worker is
installed by this change. Its launch colour is a fallback; browser theme-colour metadata follows
the current appearance. The deferred signed-in shell shows a viewport-sized themed skeleton.

On phones, metric, period and **History options** (⋮) share one compact row directly above a larger
plot. Options contains the History/Statistics view picker, refresh, export, unit help and full
selected bounds/timezone. Pan/zoom/reset remain under **Chart tools** below the plot; touch and
keyboard shortcuts also work directly on it. Statistics shows its plot before the detailed summary
and table. Wider screens use labelled Entity/Period selectors in one toolbar, followed by a subtle
History/Statistics switch and refresh/export actions.

## Retention, storage and backup

History retention deletes readings strictly older than the saved window in bounded batches, so a
large cleanup does not hold the storage writer open for the whole pass. Query boundaries, gaps and
exports are unchanged. Keys that sort before the cutoff but cannot be parsed as readings are
treated as expired and removed; they were never queryable.

Readings now use a per-device, per-expose layout (`metrics/<device>/<expose>/<timestamp>`). On the
first start after upgrading, the hub copies existing readings to the new layout in the background.
Queries keep reading the old layout until that copy finishes, and new reports are written to both
during the copy; this makes an interrupted upgrade safe to restart. Numeric history also gains
1-minute and 1-hour aggregate buckets under reserved per-device names. They are generated in the
background from completed raw windows, backfilled from retained history, and pruned at the same
retention cutoff; the system-health snapshot reports `backfilling`, `ready` or `failed`. If the
rollup layer is unavailable, history falls back to raw readings. Clean shutdown flushes buffered
reports. If the process is killed, at most the last second of accepted readings can be lost.
Backups flush buffered reports first, and the system-health snapshot reports the migration as
`pending`, `complete`, `failed` or `canceled`; a failure keeps the old layout readable and is
retried on the next start. Rollups expire with the same retention cutoff; the bucket containing
the cutoff is retained so it can still represent newer raw samples, which means that single
boundary bucket can include samples already removed from raw storage. An explicit purge is
stricter: every rollup bucket that starts before the purge cutoff is removed. A history query
starting before the retained rollup coverage is marked partial and names its covered window.

The old layout is retained for rollback and old-data reads. An older binary can read
pre-upgrade history but does not see readings written after the new layout completed. Keep the
matching backup if you may need to roll back.

bbolt never shrinks a file by itself. After lowering retention or purging history, run
`scripts/manage-stack.sh compact` (backend stopped by the manager) to rewrite each database with
only its live pages. The command needs free space for the largest database and leaves the original
in place until the new file is synced and renamed.

The host `backup`/`restore` actions and `GET /api/system/backup` include history databases,
settings, assistant conversations, encrypted integration/provider state and automations. History is
preserved across a restore; last-known device state is not stored and returns with MQTT traffic.
Managed keyrings are excluded unless `--include-keys` is given, and external keyring files are never
included. See [Backup, restore and compaction](setup.md#backup-restore-and-compaction).
