"""Render tests for independently deployed component routes (no cluster)."""

import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import unittest


CHART = Path(__file__).resolve().parents[1]
NAMESPACE = "test-system"
COMPONENTS = ("board", "tasks", "memory", "messages", "delegation", "slack", "human-chat")


class ComponentChartTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.helm = shutil.which(os.environ.get("HELM", "helm"))
        if cls.helm is None:
            raise RuntimeError("Helm is required for component chart render tests")

    def render(self, component_urls=None, error=None, console=None):
        with tempfile.TemporaryDirectory() as directory:
            values = Path(directory) / "values.json"
            config = {} if component_urls is None else {"platform": {"componentURLs": component_urls}}
            if console is not None:
                config['console'] = console
            values.write_text(json.dumps(config))
            result = subprocess.run(
                [self.helm, "template", "test", str(CHART), "--namespace", NAMESPACE, "-f", str(values)],
                text=True, capture_output=True, check=False,
            )
        if error is not None:
            self.assertNotEqual(result.returncode, 0, result.stdout)
            self.assertIn(error, result.stderr.replace("/", "."))
        else:
            self.assertEqual(result.returncode, 0, result.stderr)
        return result.stdout

    def routing(self, rendered):
        value = re.search(r'(?m)^\s*- name: STEADMESH_COMPONENT_URLS\n\s+value: (.+)$', rendered)
        self.assertIsNotNone(value)
        return json.loads(json.loads(value.group(1)))

    def test_monolithic_default(self):
        rendered = self.render()
        self.assertEqual(self.routing(rendered), {})
        self.assertNotIn("type: Recreate", rendered)
        self.assertNotIn("name: steadmesh-board", rendered)

    def test_core_routes_to_separate_component_services_not_owned_by_chart(self):
        urls = {name: f"http://steadmesh-{name}.{NAMESPACE}.svc:8080" for name in COMPONENTS}
        rendered = self.render(urls)
        self.assertEqual(self.routing(rendered), urls)
        self.assertIn("type: Recreate", rendered)
        for name in COMPONENTS:
            self.assertNotRegex(rendered, rf"(?m)^  name: steadmesh-{name}$")

    def test_board_only_does_not_enable_other_components(self):
        urls = {"board": f"http://steadmesh-board.{NAMESPACE}.svc:8080"}
        rendered = self.render(urls)
        self.assertEqual(self.routing(rendered), urls)
        self.assertNotIn("type: Recreate", rendered)

    def test_console_review_is_explicit(self):
        disabled = self.render(console={"enabled": True})
        self.assertRegex(disabled, r'name: CONSOLE_REVIEW_PRIVATE_CHATS\n\s+value: "false"')
        self.assertRegex(disabled, r'name: CONSOLE_PROJECT_COMPARTMENTS\n\s+value: ""')
        enabled = self.render(console={"enabled": True, "reviewPrivateChats": True, "projectCompartments": ["engineering", "research"]})
        self.assertRegex(enabled, r'name: CONSOLE_REVIEW_PRIVATE_CHATS\n\s+value: "true"')
        self.assertRegex(enabled, r'name: CONSOLE_PROJECT_COMPARTMENTS\n\s+value: "engineering,research"')
        self.render(console={"enabled": True, "projectCompartments": ["*"]}, error="projectCompartments")

    def test_rejects_invalid_routes(self):
        self.render({"unrecognized": "http://localhost:8080"}, error="unrecognized")
        for url in ["http://example.org:8080", "http://steadmesh-tasks.test-system.svc:8080",
                    "http://steadmesh-board.other-system.svc:8080", "https://steadmesh-board.test-system.svc:8080",
                    "http://steadmesh-board.test-system.svc:8080/path"]:
            with self.subTest(url=url):
                self.render({"board": url}, error="platform.componentURLs.board must be")


if __name__ == "__main__":
    unittest.main()
