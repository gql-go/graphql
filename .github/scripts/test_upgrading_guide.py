import io
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path

import upgrading_guide as upgrading

INDEX = "---\ntitle: Next release\n---\n\nChanges not released yet.\n\n{{% upgrading-entries %}}\n"
PAGE = "---\ntitle: v0.20\nweight: 80\n---\n\n## v0.20.0\n\n### Old\n\nText.\n"


class UpgradingGuideTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.guide = Path(directory.name)
        (self.guide / "next").mkdir()
        self.add("next/index.md", INDEX)

    def add(self, name, text):
        (self.guide / name).parent.mkdir(exist_ok=True)
        upgrading.write(self.guide / name, text)

    def run_main(self, *args):
        output = io.StringIO()
        with redirect_stdout(output), redirect_stderr(output):
            code = upgrading.main(list(args), self.guide)
        return code, output.getvalue()

    def test_current_entries_are_valid(self):
        guide = Path(__file__).resolve().parents[2] / upgrading.GUIDE
        upgrading.entries(guide)

    def test_current_pages_are_read(self):
        guide = Path(__file__).resolve().parents[2] / upgrading.GUIDE
        for page in guide.glob("v*.md"):
            with self.subTest(page.name):
                text = upgrading.read(page)
                versions = [number for level, number in upgrading.headings(text) if level == 2]
                self.assertTrue(all(text.splitlines()[number].startswith("## v0.") for number in versions))

    def test_check(self):
        self.assertEqual(self.run_main("check"), (0, ""))
        for name, text in (
            ("next/a.md", "### A\n"),
            ("next/index.md", INDEX + "\n### A\n"),
            ("next/index.md", INDEX + "\n## A\n"),
            ("next.md", "### A\n"),
            ("next/a.markdown", "### A\n"),
            ("next/sub/a.md", "### A\n"),
        ):
            with self.subTest(name=name, text=text):
                self.add(name, text)
                code, output = self.run_main("check")
                self.assertEqual(code, 1)
                self.assertIn(name, output)
                (self.guide / name).unlink()
                self.add("next/index.md", INDEX)

    def test_check_ignores_front_matter(self):
        self.add("next/index.md", INDEX.replace("title:", "# A comment\ntitle:"))
        self.assertEqual(self.run_main("check"), (0, ""))

    def test_check_without_the_page_fails(self):
        (self.guide / "next/index.md").unlink()
        code, output = self.run_main("check")
        self.assertEqual(code, 1)
        self.assertIn("does not exist", output)

    def test_prepare_new_page(self):
        self.add("next/b.md", "### B\n\n```sh\n# Before\n## Not a heading\n```\n")
        self.add("next/a.md", "\n### A\n\n| C |\n|---|\n\n---\n\nText.\n\n")
        code, output = self.run_main("prepare", "v0.21.0")
        self.assertEqual(code, 0, output)
        self.assertEqual(
            upgrading.read(self.guide / "v0.21.md"),
            "---\ntitle: v0.21\n"
            'description: "Behaviour changes in gql-go/graphql v0.21: who is affected, what changed and how to adjust."\n'
            "weight: 79\n---\n\n## v0.21.0\n\n### A\n\n| C |\n|---|\n\n---\n\nText.\n\n### B\n\n```sh\n# Before\n## Not a heading\n```\n",
        )
        self.assertEqual(self.run_main("check"), (0, ""))
        self.assertEqual(upgrading.read(self.guide / "next/index.md"), INDEX)

    def test_prepare_patch_comes_first(self):
        self.add("v0.20.md", PAGE)
        self.add("next/a.md", "### A\n")
        self.assertEqual(self.run_main("prepare", "v0.20.1")[0], 0)
        self.assertEqual(
            upgrading.read(self.guide / "v0.20.md"),
            PAGE.replace("## v0.20.0", "## v0.20.1\n\n### A\n\n## v0.20.0"),
        )

    def test_prepare_goes_between_newer_and_older_patches(self):
        newer = PAGE.replace("## v0.20.0", "## v0.20.3\n\n### New\n\n## v0.20.0")
        self.add("v0.20.md", newer)
        self.add("next/a.md", "### A\n")
        self.assertEqual(self.run_main("prepare", "v0.20.2")[0], 0)
        self.assertEqual(
            upgrading.read(self.guide / "v0.20.md"),
            newer.replace("## v0.20.0", "## v0.20.2\n\n### A\n\n## v0.20.0"),
        )
        self.add("v0.19.md", PAGE.replace("v0.20.0", "v0.19.5"))
        self.add("next/a.md", "### A\n")
        self.assertEqual(self.run_main("prepare", "v0.19.1")[0], 0)
        self.assertTrue(upgrading.read(self.guide / "v0.19.md").endswith("Text.\n\n## v0.19.1\n\n### A\n"))

    def test_prepare_reads_code_in_lists(self):
        for block in ("- B:\n\n  ```md\n  ## C\n  ```\n", "1. B:\n\n   ~~~md\n   ## C\n   - ~~~\n   ~~~\n"):
            with self.subTest(block):
                entry = f"### A\n\n{block}"
                self.add("next/a.md", entry)
                self.assertEqual(self.run_main("prepare", "v0.21.0"), (0, f"Moved 1 entries to {(self.guide / 'v0.21.md').as_posix()}.\n"))
                self.assertIn(entry, upgrading.read(self.guide / "v0.21.md"))
                (self.guide / "v0.21.md").unlink()

    def test_prepare_adds_to_a_section_that_exists(self):
        older = "## v0.20.0\n\n```inline``` code.\n\n### Old\n\n````md\n## v0.20.1\n```\n````\n"
        self.add("v0.20.md", PAGE.replace("v0.20.0", "v0.20.1") + "\n" + older)
        self.add("next/a.md", "### A\n")
        self.assertEqual(self.run_main("prepare", "v0.20.1")[0], 0)
        self.assertEqual(
            upgrading.read(self.guide / "v0.20.md"),
            PAGE.replace("v0.20.0", "v0.20.1") + "\n### A\n\n" + older,
        )

    def test_prepare_rejects(self):
        for name, files, version in (
            ("version", {"next/a.md": "### A\n"}, "v0.21.0-rc.1"),
            ("no entries", {}, "v0.21.0"),
            ("title level", {"next/a.md": "## A\n"}, "v0.21.0"),
            ("text before the title", {"next/a.md": "Text.\n\n### A\n"}, "v0.21.0"),
            ("two entries", {"next/a.md": "### A\n\n#### Part\n\n### B\n"}, "v0.21.0"),
            ("higher heading inside", {"next/a.md": "### A\n\n## B\n"}, "v0.21.0"),
            ("empty file", {"next/a.md": ""}, "v0.21.0"),
            ("front matter", {"next/a.md": "---\ntitle: A\n---\n\n### A\n"}, "v0.21.0"),
            ("open code block", {"next/a.md": "### A\n\n```go\nx := 1\n"}, "v0.21.0"),
            ("code block in a list marker", {"next/a.md": "### A\n\n- ```md\n  ## B\n  ```\n"}, "v0.21.0"),
            ("indented code block", {"next/a.md": "### A\n\n    ~~~\n\n## B\n\n    ~~~\n"}, "v0.21.0"),
            ("code block closed outside its list", {"next/a.md": "### A\n\n- B:\n\n  ```go\n  x\n```\n"}, "v0.21.0"),
            ("open comment", {"next/a.md": "### A\n\n<!-- TODO\n"}, "v0.21.0"),
            ("heading in a quote", {"next/a.md": "### A\n\n> ## B\n"}, "v0.21.0"),
            ("heading in a list", {"next/a.md": "### A\n\n- ## B\n"}, "v0.21.0"),
            ("inline code, underlined", {"next/a.md": "### A\n\n```b```\n---\n"}, "v0.21.0"),
            ("other extension", {"next/a.markdown": "### A\n"}, "v0.21.0"),
            ("section page", {"next/_index.md": "### A\n"}, "v0.21.0"),
            ("hidden file", {"next/.a.md": "### A\n"}, "v0.21.0"),
            ("upper case", {"next/AddFieldConfig.md": "### A\n"}, "v0.21.0"),
            ("underlined heading", {"next/a.md": "### A\n\nB\n---\n"}, "v0.21.0"),
            ("directory", {"next/sub/a.md": "### A\n"}, "v0.21.0"),
            ("relative link", {"next/a.md": '### A\n\n[B]({{< relref "../v0.19#b" >}})\n'}, "v0.21.0"),
            ("relative link by name", {"next/a.md": "### A\n\n[B]({{% ref path='v0.19' %}})\n"}, "v0.21.0"),
            ("relative link without quotes", {"next/a.md": "### A\n\n[B]({{< relref v0.19 >}})\n"}, "v0.21.0"),
            ("entry in the index", {"next/a.md": "### A\n", "next/index.md": INDEX + "\n### B\n"}, "v0.21.0"),
        ):
            with self.subTest(name):
                for path, text in files.items():
                    self.add(path, text)
                code, output = self.run_main("prepare", version)
                self.assertEqual(code, 1)
                self.assertIn("::error::", output)
                self.assertFalse((self.guide / "v0.21.md").exists())
                for path, text in files.items():
                    self.assertEqual(upgrading.read(self.guide / path), text)
                    (self.guide / path).unlink()
                self.add("next/index.md", INDEX)

    def test_prepare_keeps_links_from_the_root(self):
        entry = '### A\n\n[B]({{< relref "/docs/upgrading/v0.19#v0192" >}})\n'
        self.add("next/a.md", entry)
        self.assertEqual(self.run_main("prepare", "v0.21.0")[0], 0)
        self.assertTrue(upgrading.read(self.guide / "v0.21.md").endswith("## v0.21.0\n\n" + entry))

    def test_usage(self):
        for args in ((), ("prepare",), ("other",)):
            self.assertEqual(self.run_main(*args)[0], 2)


if __name__ == "__main__":
    unittest.main()
