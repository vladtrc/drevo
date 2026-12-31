import json
import os
from pathlib import Path
import re
import shutil
import sys
import tempfile
import unittest
import yaml

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "scripts"))

import build  # noqa: E402
import import_gedcom  # noqa: E402
import init_archive  # noqa: E402
import validate  # noqa: E402


class TestTemplateArchive(unittest.TestCase):
    def test_demo_archive_validates_cleanly(self):
        errors, warnings, people, _, _ = validate.validate(base_dir=str(ROOT))
        self.assertEqual(errors, [], f"Unexpected errors: {errors}")
        self.assertEqual(warnings, [], f"Unexpected warnings: {warnings}")
        self.assertGreaterEqual(len(people), 10)

    def test_public_build_masks_living_and_non_redistributable_scans(self):
        _, cfg, people, person_dirs, uncl = validate.load_archive(str(ROOT))
        local_data, local_counts = build.build_site_data(
            people, person_dirs, uncl, cfg, public_only=False, base_dir=str(ROOT)
        )
        pub_data, pub_counts = build.build_site_data(
            people, person_dirs, uncl, cfg, public_only=True, base_dir=str(ROOT)
        )

        # Local has all 3 demo scans (1 redistributable family doc + 2 archive scans)
        self.assertEqual(local_counts["records"], 3)
        # Public must keep only redistributable=True scan in gallery
        self.assertEqual(pub_counts["records"], 1)
        self.assertEqual(pub_data["records"][0]["id"], "D-0001")

        # Ivan's archive doc (redistributable: false) stays cited with URL, but img is hidden
        ivan_pub = next(p for p in pub_data["persons"] if p["id"] == "sokolov-ivan-1914")
        self.assertEqual(len(ivan_pub["artifacts"]), 1)
        self.assertIsNone(ivan_pub["artifacts"][0]["img"])
        self.assertTrue(ivan_pub["artifacts"][0]["scan_hidden"])
        self.assertTrue(ivan_pub["artifacts"][0]["url"].startswith("https://"))

        # Living proband details must be masked in public mode
        alex_pub = next(p for p in pub_data["persons"] if p["id"] == "sokolov-alexey-1996")
        self.assertIsNone(alex_pub["birth"])
        self.assertEqual(alex_pub["place"], "")
        self.assertEqual(alex_pub["notes"], "")

    def test_gedcom_public_and_roundtrip_import(self):
        _, _, people, _, _ = validate.load_archive(str(ROOT))
        with tempfile.TemporaryDirectory() as td:
            ged_full = Path(td) / "full.ged"
            ged_pub = Path(td) / "pub.ged"

            n_indi, n_fam = build.build_gedcom(people, str(ged_full), public_only=False)
            self.assertGreaterEqual(n_indi, 10)
            self.assertGreaterEqual(n_fam, 4)

            build.build_gedcom(people, str(ged_pub), public_only=True)
            pub_text = ged_pub.read_text(encoding="utf-8")
            self.assertIn("1 RESN privacy", pub_text)
            self.assertIn("@#DJULIAN@ 3 FEB 1914", pub_text)

            # Import full.ged into an isolated copy of the template and validate it!
            work = Path(td) / "imported_repo"
            work.mkdir()
            shutil.copy2(ROOT / "schema.yaml", work / "schema.yaml")
            written, proband_slug, branches = import_gedcom.import_gedcom(
                str(ged_full), base_dir=str(work), clear_demo=True, proband_name="Соколов Алексей"
            )
            self.assertEqual(written, n_indi)
            self.assertEqual(proband_slug, "sokolov-alexey-1996")
            self.assertGreaterEqual(len(branches), 1)

            errors, _, imp_people, _, _ = validate.validate(base_dir=str(work))
            self.assertEqual(errors, [], f"Imported archive has validation errors: {errors}")
            self.assertEqual(len(imp_people), n_indi)

    def test_init_archive_scaffolds_valid_minimal_repo(self):
        with tempfile.TemporaryDirectory() as td:
            work = Path(td) / "fresh_repo"
            (work / "scripts").mkdir(parents=True)
            (work / "site" / "vendor").mkdir(parents=True)
            shutil.copy2(ROOT / "schema.yaml", work / "schema.yaml")
            shutil.copy2(ROOT / "site" / "template.html", work / "site" / "template.html")
            for sc in ("validate.py", "build.py", "import_gedcom.py", "init_archive.py"):
                shutil.copy2(ROOT / "scripts" / sc, work / "scripts" / sc)

            proband_id, pdir = init_archive.init_archive(
                work,
                title="Древо семьи Петровых",
                proband_full="Петров Иван Сергеевич",
                proband_sex="M",
                proband_year=1992,
                proband_place="г. Казань",
                branches_spec=[{"name": "Петровы", "sub": "Татарстан"}, {"name": "Смирновы", "sub": "Киров"}],
                build_after=True,
            )
            self.assertEqual(proband_id, "petrov-ivan-1992")
            self.assertTrue((pdir / "data.yaml").is_file())
            self.assertTrue((work / "site" / "index.html").is_file())
            self.assertTrue((work / "family.ged").is_file())

            errors, warnings, people, _, _ = validate.validate(base_dir=str(work))
            self.assertEqual(errors, [], f"Init archive errors: {errors}")
            self.assertEqual(warnings, [], f"Init archive warnings: {warnings}")
            self.assertEqual(len(people), 1)

    def test_rendered_index_html_has_valid_json_payload(self):
        html = (ROOT / "site" / "index.html").read_text(encoding="utf-8")
        m = re.search(r"const DATA = (\{.*?\});\n", html, re.S)
        self.assertIsNotNone(m, "const DATA missing in site/index.html")
        payload = json.loads(m.group(1).replace("<\\/", "</"))
        self.assertEqual(payload["meta"]["proband"], "sokolov-alexey-1996")
        self.assertEqual(len(payload["branches"]), 4)


if __name__ == "__main__":
    unittest.main()
