#!/bin/sh
# Lines up the scan-timing journal entries of a phone scan's trip, oldest
# first: Pocket's arrival, deskscan's import stages, rigd's relay to the tray,
# the window start, and the pane asking for the image (plan/11, 2026-12-03).
#
# usage: tools/scan-timing.sh [since]    since defaults to "-1 hour"
#
# Read the gaps between the timestamps as well as each line's own numbers:
#   received.upload_ms   phone -> laptop transfer (Pocket over the LAN)
#   import.phone_age_ms  Tulip packed it -> deskscan started (phone clock)
#   import.*_ms          deskscan's own work, by stage
#   relay.age_ms         rigd's pane.show -> the tray read it
#   window cold=true     a new window process; cold=false it was open
#   shown.after_import_ms  deskscan finished -> the pane asked for the image
since=${1:--1 hour}
journalctl --user --since "$since" -o short-precise --no-pager |
  grep 'scan-timing' |
  sed -E 's/^([A-Z][a-z]{2} [0-9]+ )([0-9:.]{12})[0-9]* [^ ]+ ([^:]+): (.*scan-timing )?/\2  /; s/source=//; s/ stage=/ /'
