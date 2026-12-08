import importlib.util
from pathlib import Path
from types import SimpleNamespace
import unittest
from unittest.mock import patch


spec = importlib.util.spec_from_file_location('collector', Path(__file__).with_name('server_metrics_collector.py'))
collector = importlib.util.module_from_spec(spec)
spec.loader.exec_module(collector)


class CollectorTests(unittest.TestCase):
    def test_collect_uses_container_cpu_quota_and_actual_network_rate(self):
        disk = SimpleNamespace(f_blocks=100, f_bfree=25)
        with patch.object(collector, 'cpu_counter', side_effect=[(100, 50), (200, 80)]), \
             patch.object(collector, 'cgroup_cpu_counter', side_effect=[(0, 2), (1_000_000, 2)]), \
             patch.object(collector, 'network_counter', side_effect=[1000, 1_001_000]), \
             patch.object(collector.time, 'monotonic', side_effect=[10, 11]), \
             patch.object(collector.time, 'sleep'), \
             patch.object(collector, 'memory_usage', return_value=50), \
             patch.object(collector, 'gpu_usage', return_value={'gpu': 30, 'temperature': 60}), \
             patch.object(collector.os, 'statvfs', return_value=disk, create=True):
            sample = collector.collect('/data')
        self.assertEqual(sample, {'cpu': 50, 'memory': 50, 'disk': 75,
                                  'network': 8, 'gpu': 30, 'temperature': 60})

    def test_gpu_unavailable_is_not_reported_as_zero(self):
        with patch.object(collector.subprocess, 'check_output', side_effect=OSError()):
            self.assertEqual(collector.gpu_usage(), {'gpu': None, 'temperature': None})

    def test_multiple_gpus_report_average_utilization_and_hottest_temperature(self):
        with patch.object(collector.subprocess, 'check_output', return_value='20, 60\n80, 75\n'):
            self.assertEqual(collector.gpu_usage(), {'gpu': 50, 'temperature': 75})


if __name__ == '__main__':
    unittest.main()
