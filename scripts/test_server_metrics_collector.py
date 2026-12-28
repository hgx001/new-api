import importlib.util
from pathlib import Path
from types import SimpleNamespace
import unittest
import io
from unittest.mock import patch


spec = importlib.util.spec_from_file_location('collector', Path(__file__).with_name('server_metrics_collector.py'))
collector = importlib.util.module_from_spec(spec)
spec.loader.exec_module(collector)


class CollectorTests(unittest.TestCase):
    def test_attribution_requires_unique_task_and_exclusive_comfy_gpu_process(self):
        state = '{"task-1": {"prompt_id": "prompt-1"}}'
        def inspect(queue_text, process_text, cmdlines):
            with patch.object(collector.urllib.request, 'urlopen', return_value=io.BytesIO(queue_text.encode())), \
                 patch('builtins.open', return_value=io.StringIO(state)), \
                 patch.object(collector.subprocess, 'check_output', return_value=process_text), \
                 patch.object(collector.Path, 'read_bytes', side_effect=cmdlines):
                return collector.active_gateway_tasks('/state')
        queue = '{"queue_running": [[0, "prompt-1"]]}'
        comfy = b'python\x00main.py\x00--port\x008188\x00'
        self.assertEqual(inspect(queue, '123\n', [comfy]), ((123,), ('task-1',), ()))
        self.assertIsNone(inspect(queue, '123\n456\n', [comfy, b'python\x00other.py\x00']))
        self.assertIsNone(inspect('{"queue_running": [[0, "unknown"]]}', '123\n', [comfy]))

    def test_attribution_only_marks_verified_gateway_tasks(self):
        queue = io.BytesIO(b'{"queue_running": [[0, "prompt-1"], [1, "prompt-2"]]}')
        state = '{"image": {"prompt_id": "prompt-1", "monitor_newapi": true}, "other": {"prompt_id": "prompt-2"}}'
        with patch.object(collector.urllib.request, 'urlopen', return_value=queue), \
             patch('builtins.open', return_value=io.StringIO(state)), \
             patch.object(collector.subprocess, 'check_output', return_value='123\n'), \
             patch.object(collector.Path, 'read_bytes', return_value=b'python\x00main.py\x00--port\x008188\x00'):
            self.assertEqual(collector.active_gateway_tasks('/state'), ((123,), ('image', 'other'), ('image',)))

    def test_unknown_gpu_process_prevents_attribution(self):
        queue = io.BytesIO(b'{"queue_running": [[0, "prompt-1"]]}')
        state = '{"task-1": {"prompt_id": "prompt-1"}}'
        with patch.object(collector.urllib.request, 'urlopen', return_value=queue), \
             patch('builtins.open', return_value=io.StringIO(state)), \
             patch.object(collector.subprocess, 'check_output', return_value='123\n'), \
             patch.object(collector.Path, 'read_bytes', return_value=b'python\x00other.py\x00'):
            self.assertIsNone(collector.active_gateway_tasks('/state'))

    def test_attribution_is_only_sent_when_snapshots_match(self):
        disk = SimpleNamespace(f_blocks=100, f_bfree=25)
        def run(before, after):
            with patch.object(collector, 'cpu_counter', side_effect=[(100, 50), (200, 80)]), \
                 patch.object(collector, 'cgroup_cpu_counter', return_value=None), \
                 patch.object(collector, 'network_counter', side_effect=[1000, 2000]), \
                 patch.object(collector.time, 'monotonic', side_effect=[10, 11]), \
                 patch.object(collector.time, 'sleep'), \
                 patch.object(collector, 'memory_usage', return_value=50), \
                 patch.object(collector, 'gpu_usage', return_value={'gpu': 80, 'temperature': 60}), \
                 patch.object(collector, 'active_gateway_tasks', side_effect=[before, after]), \
                 patch.object(collector.os, 'statvfs', return_value=disk, create=True):
                return collector.collect('/data', attribution_state_file='/state')
        stable = ((123,), ('gateway-id',), ())
        self.assertEqual(run(stable, stable)['active_task_ids'], ['gateway-id'])
        self.assertNotIn('active_task_ids', run(stable, ((123,), ('another-id',), ())))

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

    def test_lease_active_only_when_non_platform_process_holds_gpu(self):
        comfy = b'python\x00main.py\x00--port\x008188\x00'
        asr = b'./venv-asr/bin/python\x00asr_server.py\x00'
        platform_llama = b'/opt/arcreel/llama.cpp/build/bin/llama-server\x00--host\x00127.0.0.1\x00--port\x008091\x00'
        lease_llama = b'/home/lease/llama-server\x00--port\x009999\x00'
        lease = b'python\x00train.py\x00'
        def detect(process_text, cmdlines):
            with patch.object(collector.subprocess, 'check_output', return_value=process_text), \
                 patch.object(collector.Path, 'read_bytes', side_effect=cmdlines):
                return collector.lease_user_gpu_active()
        self.assertFalse(detect('123\n456\n', [comfy, asr]))
        self.assertFalse(detect('123\n', [platform_llama]))
        self.assertFalse(detect('', []))
        self.assertTrue(detect('123\n456\n', [comfy, lease]))
        self.assertTrue(detect('123\n', [lease_llama]))
        self.assertTrue(detect('789\n', [lease]))
        with patch.object(collector.subprocess, 'check_output', side_effect=OSError()):
            self.assertIsNone(collector.lease_user_gpu_active())

    def test_collect_reports_lease_active_only_when_enabled(self):
        disk = SimpleNamespace(f_blocks=100, f_bfree=25)
        def run(lease_attribution, active):
            with patch.object(collector, 'cpu_counter', side_effect=[(100, 50), (200, 80)]), \
                 patch.object(collector, 'cgroup_cpu_counter', return_value=None), \
                 patch.object(collector, 'network_counter', side_effect=[1000, 2000]), \
                 patch.object(collector.time, 'monotonic', side_effect=[10, 11]), \
                 patch.object(collector.time, 'sleep'), \
                 patch.object(collector, 'memory_usage', return_value=50), \
                 patch.object(collector, 'gpu_usage', return_value={'gpu': 80, 'temperature': 60}), \
                 patch.object(collector, 'lease_user_gpu_active', return_value=active), \
                 patch.object(collector.os, 'statvfs', return_value=disk, create=True):
                return collector.collect('/data', lease_attribution=lease_attribution)
        self.assertNotIn('lease_active', run(False, False))
        self.assertIs(run(True, False)['lease_active'], False)
        self.assertIs(run(True, True)['lease_active'], True)


if __name__ == '__main__':
    unittest.main()
