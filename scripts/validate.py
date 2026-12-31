#!/usr/bin/env python3
"""Validate all /people/<family>/<person>/data.yaml folders and /unclassified/index.yaml against /schema.yaml + /archive.yaml."""
import datetime
import hashlib
import os
from pathlib import Path
import re
import sys
import yaml

BASE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
DEFAULT_LIVING_CUTOFF_YEARS = 110


def rel_target_id(item):
    if item is None:
        return None
    if isinstance(item, dict):
        return item.get("id")
    return item


def rel_status(item):
    if isinstance(item, dict):
        return item.get("status")
    return None


def is_presumed_living(person, current_year=None, cutoff_years=DEFAULT_LIVING_CUTOFF_YEARS):
    """Apply strict living-privacy rule (living='living', or unknown without death and born >= current_year - cutoff)."""
    if current_year is None:
        current_year = datetime.date.today().year
    living = person.get("living")
    if living == "living":
        return True
    if living == "deceased":
        return False
    death = person.get("death") or {}
    if death.get("year") is not None or death.get("date"):
        return False
    birth = person.get("birth") or {}
    byear = birth.get("year")
    if byear is None:
        gen = (person.get("bloodline") or {}).get("generation")
        return gen is not None and gen <= 4
    return byear >= (current_year - cutoff_years)


def sha256_file(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def load_archive(base_dir=None):
    root = base_dir or BASE
    with open(os.path.join(root, "schema.yaml"), encoding="utf-8") as f:
        schema = yaml.safe_load(f)
    cfg_path = os.path.join(root, "archive.yaml")
    cfg = yaml.safe_load(Path(cfg_path).read_text(encoding="utf-8")) if os.path.exists(cfg_path) else {}

    people = {}       # person_id -> dict
    person_dirs = {}  # person_id -> relative folder path from root

    people_root = os.path.join(root, "people")
    if os.path.isdir(people_root):
        for entry in sorted(os.listdir(people_root)):
            pdir = os.path.join(people_root, entry)
            if not os.path.isdir(pdir) or entry.startswith((".", "_")):
                continue
            direct_yp = os.path.join(pdir, "data.yaml")
            if os.path.exists(direct_yp):
                with open(direct_yp, encoding="utf-8") as f:
                    d = yaml.safe_load(f)
                rel = f"people/{entry}"
                pid = (d or {}).get("id") or entry
                people[pid] = d
                person_dirs[pid] = rel
            else:
                for sub in sorted(os.listdir(pdir)):
                    sdir = os.path.join(pdir, sub)
                    yp = os.path.join(sdir, "data.yaml")
                    if os.path.isdir(sdir) and os.path.exists(yp):
                        with open(yp, encoding="utf-8") as f:
                            d = yaml.safe_load(f)
                        rel = f"people/{entry}/{sub}"
                        pid = (d or {}).get("id") or f"{entry}-{sub}"
                        people[pid] = d
                        person_dirs[pid] = rel

    uncl_path = os.path.join(root, "unclassified", "index.yaml")
    uncl = yaml.safe_load(Path(uncl_path).read_text(encoding="utf-8")) if os.path.exists(uncl_path) else {"docs": []}
    if not isinstance(uncl, dict):
        uncl = {"docs": []}
    return schema, cfg, people, person_dirs, uncl


def validate(check_sha=True, current_year=None, base_dir=None):
    root = base_dir or BASE
    if current_year is None:
        current_year = datetime.date.today().year
    schema, cfg, people, person_dirs, uncl = load_archive(root)
    errors = []
    warnings = []

    enums = schema["enums"]
    slug_re = re.compile(schema["conventions"]["person_folder_pattern"])
    required = schema["person_schema"]["required"]
    cutoff_years = int((cfg.get("privacy") or {}).get("living_cutoff_years", DEFAULT_LIVING_CUTOFF_YEARS))

    allowed_branches = set((cfg.get("branches") or {}).keys()) | {"proband"}
    if not allowed_branches - {"proband"}:
        warnings.append("archive.yaml: no branches defined under 'branches'")

    if not people:
        errors.append("No person folders (people/*/*/data.yaml) found!")
        return errors, warnings, people, person_dirs, uncl

    proband_id = cfg.get("proband")
    if proband_id and proband_id not in people:
        errors.append(f"archive.yaml: proband '{proband_id}' not found in people/")

    # 1. Per-person schema & file validation
    doc_registry = {}
    claim_registry = {}

    def canonical_doc_target(base_p, doc_obj):
        if doc_obj.get("file"):
            fp = os.path.normpath(os.path.join(base_p, doc_obj["file"]))
            return ("file", os.path.relpath(fp, root).replace("\\", "/"))
        if doc_obj.get("ref"):
            fp = os.path.normpath(os.path.join(base_p, doc_obj["ref"]))
            return ("file", os.path.relpath(fp, root).replace("\\", "/"))
        omitted = doc_obj.get("export_omitted")
        if isinstance(omitted, dict) and omitted.get("file"):
            return ("omitted", str(omitted["file"]).replace("\\", "/"))
        if doc_obj.get("url"):
            u = str(doc_obj["url"])
            if not u.startswith(("http://", "https://")):
                fp = os.path.normpath(os.path.join(base_p, u))
                return ("url", os.path.relpath(fp, root).replace("\\", "/"))
            return ("url", u)
        return ("none", (doc_obj.get("title") or "").strip())

    def register_doc_id(doc_obj, base_p, src_label):
        did = doc_obj.get("id")
        if not did:
            return
        target = canonical_doc_target(base_p, doc_obj)
        title = (doc_obj.get("title") or "").strip()
        if did in doc_registry:
            prev_target, _, prev_src = doc_registry[did]
            if target != prev_target:
                errors.append(
                    f"{src_label}: doc ID collision '{did}' ({target[1]} vs {prev_target[1]} in {prev_src})"
                )
        else:
            doc_registry[did] = (target, title, src_label)

    for pid, d in people.items():
        rel_dir = person_dirs[pid]
        if not isinstance(d, dict):
            errors.append(f"{rel_dir}/data.yaml is not a YAML mapping")
            continue
        if not slug_re.match(pid):
            errors.append(f"{rel_dir}: id '{pid}' violates slug pattern")
        for req in required:
            if req not in d or d[req] is None:
                errors.append(f"{rel_dir}: missing required field '{req}'")

        if not isinstance(d.get("name"), dict) or not d["name"].get("full"):
            errors.append(f"{rel_dir}: missing required field 'name.full'")
        if d.get("sex") not in enums["sex"]:
            errors.append(f"{rel_dir}: invalid sex '{d.get('sex')}'")
        if d.get("living") not in enums["living"]:
            errors.append(f"{rel_dir}: invalid living '{d.get('living')}'")
        if d.get("status") not in enums["status"]:
            errors.append(f"{rel_dir}: invalid status '{d.get('status')}'")
        if d.get("privacy") is not None and d.get("privacy") not in enums["privacy"]:
            errors.append(f"{rel_dir}: invalid privacy '{d.get('privacy')}'")

        bl = d.get("bloodline") or {}
        if bl.get("scope") not in enums["bloodline_scope"]:
            errors.append(f"{rel_dir}: invalid bloodline.scope '{bl.get('scope')}'")
        if bl.get("branch") not in allowed_branches:
            errors.append(
                f"{rel_dir}: invalid bloodline.branch '{bl.get('branch')}' (expected one of {sorted(allowed_branches)})"
            )

        # Check portrait file
        port = d.get("portrait")
        if port:
            fp = os.path.normpath(os.path.join(root, rel_dir, port))
            if not os.path.exists(fp):
                errors.append(f"{rel_dir}: missing portrait file '{port}' -> {fp}")

        # Check docs files, refs, local urls, and SHA-256
        owned_files = set()
        person_abs_dir = os.path.join(root, rel_dir)
        for doc in d.get("docs") or []:
            register_doc_id(doc, person_abs_dir, rel_dir)
            if doc.get("type") and doc["type"] not in enums["doc_type"]:
                errors.append(f"{rel_dir}: doc {doc.get('id')} invalid type '{doc.get('type')}'")
            if doc.get("file"):
                fp = os.path.normpath(os.path.join(root, rel_dir, doc["file"]))
                owned_files.add(os.path.basename(fp))
                if not os.path.exists(fp):
                    errors.append(f"{rel_dir}: doc {doc.get('id')} missing local file '{doc['file']}'")
                elif check_sha and doc.get("sha256"):
                    actual = sha256_file(fp)
                    if actual != doc["sha256"] and not actual.startswith(doc["sha256"]):
                        errors.append(f"{rel_dir}: doc {doc.get('id')} sha256 mismatch")
            if doc.get("ref"):
                fp = os.path.normpath(os.path.join(root, rel_dir, doc["ref"]))
                if not os.path.exists(fp):
                    errors.append(f"{rel_dir}: doc {doc.get('id')} missing ref '{doc['ref']}' -> {fp}")
            if doc.get("url") and not str(doc["url"]).startswith(("http://", "https://")):
                fp = os.path.normpath(os.path.join(root, rel_dir, doc["url"]))
                parts = os.path.relpath(fp, root).split(os.sep)
                optional = (parts[:1] == ["context"] and not os.path.isdir(os.path.join(root, "context")))
                if not optional and not os.path.exists(fp):
                    errors.append(f"{rel_dir}: doc {doc.get('id')} missing local url '{doc['url']}' -> {fp}")

        # Claim ID collision check
        for cl in d.get("claims") or []:
            cid = cl.get("id")
            if not cid:
                continue
            ctype = cl.get("type")
            csources = tuple(sorted(cl.get("sources") or []))
            if cid in claim_registry:
                prev_type, prev_sources, prev_src = claim_registry[cid]
                if ctype != prev_type or csources != prev_sources:
                    errors.append(
                        f"{rel_dir}: claim ID collision '{cid}' (vs {prev_src})"
                    )
            else:
                claim_registry[cid] = (ctype, csources, rel_dir)

        docs_dir = os.path.join(root, rel_dir, "docs")
        if os.path.isdir(docs_dir):
            for fn in os.listdir(docs_dir):
                if fn.startswith("."):
                    continue
                if fn not in owned_files:
                    warnings.append(f"{rel_dir}/docs/{fn} is not listed in data.yaml docs[]")

    # 2. Cross-person relationships & tree hierarchy
    for pid, d in people.items():
        rel_dir = person_dirs[pid]
        rels = d.get("relations") or {}
        for parent_key in ("father", "mother"):
            p_id = rel_target_id(rels.get(parent_key))
            if p_id:
                if p_id not in people:
                    errors.append(f"{rel_dir}: relations.{parent_key} '{p_id}' not found")
                else:
                    p_children = [rel_target_id(c) for c in (people[p_id].get("relations") or {}).get("children") or []]
                    if pid not in p_children:
                        warnings.append(f"{rel_dir}: {parent_key} '{p_id}' does not list '{pid}' in children[]")

        for sp in rels.get("spouses") or []:
            sp_id = rel_target_id(sp)
            if sp_id not in people:
                errors.append(f"{rel_dir}: spouse '{sp_id}' not found")
            else:
                back = [rel_target_id(x) for x in (people[sp_id].get("relations") or {}).get("spouses") or []]
                if pid not in back:
                    warnings.append(f"{rel_dir}: spouse '{sp_id}' missing reciprocal spouse link")

        for ch in rels.get("children") or []:
            ch_id = rel_target_id(ch)
            if ch_id not in people:
                errors.append(f"{rel_dir}: child '{ch_id}' not found")

        for sb in rels.get("siblings") or []:
            sb_id = rel_target_id(sb)
            if sb_id not in people:
                errors.append(f"{rel_dir}: sibling '{sb_id}' not found")

        tp = (d.get("site") or {}).get("tree_parent")
        if tp is not None and tp not in people:
            errors.append(f"{rel_dir}: site.tree_parent '{tp}' not found")

    for pid in people:
        seen = set()
        cur = pid
        while cur:
            if cur in seen:
                errors.append(f"Cycle detected in site.tree_parent involving '{cur}'")
                break
            seen.add(cur)
            cur = (people[cur].get("site") or {}).get("tree_parent")

    # 2b. Forensic checks: biological bounds, living privacy & pre-1918 calendar
    fuzzy_precisions = {"circa", "before", "after", "range"}
    for pid, d in people.items():
        rel_dir = person_dirs[pid]
        b = d.get("birth") or {}
        de = d.get("death") or {}
        by = b.get("year")
        dy = de.get("year")

        if by is not None and dy is not None:
            if dy < by:
                errors.append(f"{rel_dir}: death.year ({dy}) is before birth.year ({by})")
            elif (dy - by) > 105:
                warnings.append(f"{rel_dir}: lifespan {dy - by} years ({by}–{dy}) exceeds 105 years")

        rels = d.get("relations") or {}
        for role in ("father", "mother"):
            raw_parent = rels.get(role)
            p_id = rel_target_id(raw_parent)
            if not p_id or p_id not in people:
                continue
            pd = people[p_id]
            pb = pd.get("birth") or {}
            pde = pd.get("death") or {}
            pby = pb.get("year")
            pdy = pde.get("year")
            is_uncertain = (
                d.get("status") != "confirmed"
                or pd.get("status") != "confirmed"
                or rel_status(raw_parent) in ("hypothesis", "candidate")
                or b.get("precision") in fuzzy_precisions
                or pb.get("precision") in fuzzy_precisions
                or pde.get("precision") in fuzzy_precisions
            )
            if by is not None and pby is not None:
                age = by - pby
                min_age = 13 if role == "mother" else 14
                if age < min_age:
                    msg = f"{rel_dir}: {role} '{p_id}' age {age} at child birth ({pby} -> {by}) is < {min_age}"
                    (warnings if is_uncertain else errors).append(msg)
                elif role == "mother" and age > 52:
                    warnings.append(f"{rel_dir}: mother '{p_id}' age {age} at child birth ({pby} -> {by}) > 52")
                elif role == "father" and age > 75:
                    warnings.append(f"{rel_dir}: father '{p_id}' age {age} at child birth ({pby} -> {by}) > 75")
            if by is not None and pdy is not None:
                pdeath_txt = str(pde.get("date") or "").lower()
                if not pdeath_txt.startswith(("после ", "after ")):
                    limit = pdy if role == "mother" else pdy + 1
                    if by > limit:
                        msg = f"{rel_dir}: child born ({by}) after {role} '{p_id}' death ({pdy})"
                        (warnings if is_uncertain else errors).append(msg)

        if is_presumed_living(d, current_year=current_year, cutoff_years=cutoff_years) and d.get("privacy", "public") == "public":
            warnings.append(
                f"{rel_dir}: living/presumed-living person (living={d.get('living')}, birth={by}) has privacy='public'"
            )

        if by is not None and by < 1918 and b.get("precision") in ("exact", "month"):
            if b.get("calendar") == "gregorian":
                btxt = str(b.get("date") or "").lower()
                if not any(tok in btxt for tok in ("н. ст.", "н.ст.", "нов.", "ст. ст.", "ст.ст.", "григ")):
                    warnings.append(
                        f"{rel_dir}: pre-1918 {b.get('precision')} birth ({b.get('date')}) has calendar='gregorian' without explicit style note"
                    )

    # 3. Validate unclassified/
    uncl_dir = os.path.join(root, "unclassified")
    listed_uncl = set()
    for item in uncl.get("docs") or []:
        register_doc_id(item, uncl_dir, "unclassified/index.yaml")
        fn = item.get("file")
        if not fn:
            if item.get("export_omitted"):
                continue
            errors.append(f"unclassified item {item.get('id')} missing 'file'")
            continue
        listed_uncl.add(fn)
        fp = os.path.join(uncl_dir, fn)
        if not os.path.exists(fp):
            errors.append(f"unclassified/{fn} listed in index.yaml does not exist")
        elif check_sha and item.get("sha256"):
            actual = sha256_file(fp)
            if actual != item["sha256"] and not actual.startswith(item["sha256"]):
                errors.append(f"unclassified/{fn}: sha256 mismatch")

    if os.path.isdir(uncl_dir):
        for fn in os.listdir(uncl_dir):
            if fn == "index.yaml" or fn.startswith("."):
                continue
            if fn not in listed_uncl:
                warnings.append(f"unclassified/{fn} is not registered in unclassified/index.yaml")

    return errors, warnings, people, person_dirs, uncl


def main():
    errors, warnings, people, person_dirs, uncl = validate()
    fams = sorted({v.split("/")[1] if v.startswith("people/") else v.split("/")[0] for v in person_dirs.values()})
    print(f"Validated {len(people)} people across {len(fams)} surname folders ({', '.join(fams)}) + {len(uncl.get('docs') or [])} unclassified docs.")
    print(f"Errors: {len(errors)} | Warnings: {len(warnings)}")
    for w in warnings:
        print("  WARN:", w)
    for e in errors:
        print("  ERROR:", e)
    sys.exit(1 if errors else 0)


if __name__ == "__main__":
    main()
