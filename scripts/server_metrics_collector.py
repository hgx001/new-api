#!/usr/bin/env python3
"""Read local Linux resource counters for the server monitoring collector.

This module performs no network requests and does not store credentials.
"""

import json
import os
from pathlib import Path
import subprocess
import time
import urllib.error
import urllib.request


def cpu_counter():
    fields = Path('/proc/stat').read_text().splitlines()[0].split()[1:]
    values = list(map(int, fields))
    return sum(values[:8]), values[3] + values[4]


def cgroup_cpu_counter():
    try:
        root = Path('/sys/fs/cgroup')
        quota, period = (root / 'cpu.max').read_text().split()
        if quota == 'max':
            return None
        capacity = int(quota) / int(period)
        fields = dict(line.split() for line in (root / 'cpu.stat').read_text().splitlines())
        if capacity > 0:
            return int(fields['usage_usec']), capacity
    except (OSError, ValueError, KeyError, ZeroDivisionError):
        pass
    return None


def network_counter():
    # Use the default route rather than summing loopback and container bridges.
    for line in Path('/proc/net/route').read_text().splitlines()[1:]:
        fields = line.split()
        if len(fields) >= 4 and fields[1] == '00000000' and int(fields[3], 16) & 1:
            interface = fields[0]
            return sum(int(Path(f'/sys/class/net/{interface}/statistics/{name}_bytes').read_text())
                       for name in ('rx', 'tx'))
    raise RuntimeError('No default network interface')


def memory_usage():
    cgroup = Path('/sys/fs/cgroup')
    try:
        limit = (cgroup / 'memory.max').read_text().strip()
        if limit != 'max':
            total = int(limit)
            current = int((cgroup / 'memory.current').read_text())
            if total > 0:
                return min(100.0, current * 100.0 / total)
    except (OSError, ValueError):
        pass
    fields = {}
    for line in Path('/proc/meminfo').read_text().splitlines():
        key, _, value = line.partition(':')
        fields[key] = int(value.split()[0])
    return 100.0 * (1 - fields['MemAvailable'] / fields['MemTotal'])


def gpu_usage():
    try:
        output = subprocess.check_output(
            ['nvidia-smi', '--query-gpu=utilization.gpu,temperature.gpu',
             '--format=csv,noheader,nounits'], text=True, timeout=5,
            stderr=subprocess.DEVNULL,
        )
        cards = [tuple(float(v.strip()) for v in line.split(','))
                 for line in output.splitlines() if line.strip()]
        if cards:
            return {'gpu': sum(c[0] for c in cards) / len(cards),
                    'temperature': max(c[1] for c in cards)}
    except (OSError, subprocess.SubprocessError, ValueError):
        pass
    return {'gpu': None, 'temperature': None}


def collect(disk_path='/', interval=1.0):
    total_before, idle_before = cpu_counter()
    cgroup_before = cgroup_cpu_counter()
    bytes_before = network_counter()
    start = time.monotonic()
    time.sleep(interval)
    total_after, idle_after = cpu_counter()
    cgroup_after = cgroup_cpu_counter()
    bytes_after = network_counter()
    elapsed = time.monotonic() - start
    total_delta = total_after - total_before
    cpu = 100.0 * (1 - (idle_after - idle_before) / total_delta) if total_delta > 0 else None
    if cgroup_before and cgroup_after and elapsed > 0 and cgroup_before[1] == cgroup_after[1]:
        cpu = max(0.0, min(100.0, (cgroup_after[0] - cgroup_before[0]) /
                           (elapsed * 1_000_000 * cgroup_after[1]) * 100.0))
    disk = os.statvfs(disk_path)
    result = {
        'cpu': cpu,
        'memory': memory_usage(),
        'disk': 100.0 * (disk.f_blocks - disk.f_bfree) / disk.f_blocks if disk.f_blocks else None,
        'network': max(0, bytes_after - bytes_before) * 8 / elapsed / 1_000_000 if elapsed > 0 else None,
    }
    result.update(gpu_usage())
    return result


def report(url, token, sample):
    request = urllib.request.Request(
        url, data=json.dumps(sample, allow_nan=False).encode('utf-8'),
        headers={'Authorization': 'Bearer ' + token, 'Content-Type': 'application/json'},
        method='POST',
    )
    with urllib.request.urlopen(request, timeout=10) as response:
        if response.status != 204:
            raise RuntimeError('Unexpected report status')


def run_agent(url, token_file, disk_path):
    while True:
        started = time.monotonic()
        try:
            token = Path(token_file).read_text().strip()
            report(url, token, collect(disk_path))
        except (OSError, ValueError, RuntimeError, urllib.error.URLError):
            # Do not print request headers, credentials, or server responses.
            print('Metrics collection or reporting failed', flush=True)
        time.sleep(max(1, 60 - (time.monotonic() - started)))


if __name__ == '__main__':
    import argparse
    parser = argparse.ArgumentParser()
    parser.add_argument('--disk-path', default='/')
    parser.add_argument('--url')
    parser.add_argument('--token-file')
    args = parser.parse_args()
    if bool(args.url) != bool(args.token_file):
        parser.error('--url and --token-file must be supplied together')
    if args.url:
        if not args.url.startswith('https://'):
            parser.error('report URL must use HTTPS')
        run_agent(args.url, args.token_file, args.disk_path)
    else:
        print(json.dumps(collect(args.disk_path), allow_nan=False))
