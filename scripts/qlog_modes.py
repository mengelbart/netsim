#!/usr/bin/env python3
"""List the congestion state changes of every media sender qlog.

Usage: scripts/qlog_modes.py QLOG_DIR

Media senders are the connections with local address 10.0.0.1. They are
listed in file modification order, which is the order the tests ran in.
"""

import glob
import json
import os
import sys


def events(path):
    with open(path) as f:
        for line in f:
            line = line.strip().lstrip("\x1e")
            if line.startswith('{"time"'):
                yield json.loads(line)


def main():
    paths = sorted(glob.glob(os.path.join(sys.argv[1], "*.sqlog")), key=os.path.getmtime)
    i = 0
    for path in paths:
        local, changes = None, []
        for e in events(path):
            if e["name"] == "quic:connection_started" and local is None:
                local = e["data"]["local"].get("address_v4", {}).get("ip")
            elif e["name"] == "quic:congestion_state_updated":
                d = e["data"]
                changes.append(f"{e['time'] / 1000:.1f}:{d.get('new')}({d.get('trigger', '')})")
        if local != "10.0.0.1":
            continue
        i += 1
        print(i, os.path.basename(path)[:12], " ".join(changes))


if __name__ == "__main__":
    main()
