#!/usr/bin/env python3
"""Build site/index.html, site/embed-preview.html, site/thumbs/*, and family.ged from Person-Bundle YAML."""
import argparse
from collections import deque
import datetime
import json
import os
import re
import sys
import yaml
from PIL import Image

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from validate import BASE, DEFAULT_LIVING_CUTOFF_YEARS, is_presumed_living, rel_target_id, validate

GEDCOM_MONTHS = {
    1: "JAN", 2: "FEB", 3: "MAR", 4: "APR", 5: "MAY", 6: "JUN",
    7: "JUL", 8: "AUG", 9: "SEP", 10: "OCT", 11: "NOV", 12: "DEC",
}

RU_MONTHS = {
    "январ": 1, "феврал": 2, "март": 3, "апрел": 4, "ма": 5, "июн": 6,
    "июл": 7, "август": 8, "сентябр": 9, "октябр": 10, "ноябр": 11, "декабр": 12,
}

SCOPE_TO_KINSHIP = {
    "direct": "direct",
    "blood_sibling": "sibling",
    "blood_candidate": "ancestor_hyp",
    "inlaw": "inlaw",
    "godparent": "godparent",
}


def _clean_gedcom_line(text, limit=240):
    s = re.sub(r"\s+", " ", str(text or "")).strip()
    return s[:limit]


def _sour_xref(doc_id):
    cleaned = re.sub(r"[^A-Za-z0-9_]", "", str(doc_id or ""))
    return f"@S{cleaned}@" if cleaned else None


def format_gedcom_date(event_dict, default_calendar="gregorian"):
    """Format a birth/death/marriage event dict into a valid GEDCOM 5.5.1 DATE value and optional NOTE."""
    if not event_dict:
        return None, None
    raw = str(event_dict.get("date") or "").strip()
    year = event_dict.get("year")
    precision = event_dict.get("precision")
    calendar = event_dict.get("calendar") or default_calendar
    low = raw.lower()

    is_julian = calendar == "julian" or "ст. ст." in low or "ст.ст." in low
    cal_prefix = "@#DJULIAN@ " if is_julian else ""

    core = re.sub(r"\([^)]*\)", "", raw).strip()
    core_low = core.lower()

    m_iso_rng = re.search(r"\b(\d{4})-(\d{2})-(\d{2})\s*\.\.\s*(\d{4})-(\d{2})-(\d{2})\b", core)
    if m_iso_rng:
        y1, mo1, da1, y2, mo2, da2 = map(int, m_iso_rng.groups())
        if 1 <= mo1 <= 12 and 1 <= da1 <= 31 and 1 <= mo2 <= 12 and 1 <= da2 <= 31:
            ged_date = f"BET {cal_prefix}{da1} {GEDCOM_MONTHS[mo1]} {y1} AND {cal_prefix}{da2} {GEDCOM_MONTHS[mo2]} {y2}"
            return ged_date, _clean_gedcom_line(raw)

    m_iso = re.search(r"\b(\d{4})-(\d{2})-(\d{2})\b", core)
    m_dmy = re.search(r"\b(\d{1,2})\.(\d{2})\.(\d{4})\b", core)
    m_ym = re.search(r"\b(\d{4})-(\d{2})\b", core)
    m_ru = re.search(r"\b(\d{1,2})\s+([а-яё]+)\s+(\d{4})\b", core_low)

    exact_token = None
    if m_iso:
        y, mo, da = int(m_iso.group(1)), int(m_iso.group(2)), int(m_iso.group(3))
        if 1 <= mo <= 12 and 1 <= da <= 31:
            exact_token = f"{da} {GEDCOM_MONTHS[mo]} {y}"
    elif m_dmy:
        da, mo, y = int(m_dmy.group(1)), int(m_dmy.group(2)), int(m_dmy.group(3))
        if 1 <= mo <= 12 and 1 <= da <= 31:
            exact_token = f"{da} {GEDCOM_MONTHS[mo]} {y}"
    elif m_ru:
        da, mword, y = int(m_ru.group(1)), m_ru.group(2), int(m_ru.group(3))
        for stem, mo in RU_MONTHS.items():
            if mword.startswith(stem):
                if 1 <= da <= 31:
                    exact_token = f"{da} {GEDCOM_MONTHS[mo]} {y}"
                break
    elif m_ym and not re.search(r"\b\d{4}-\d{4}\b", core):
        y, mo = int(m_ym.group(1)), int(m_ym.group(2))
        if 1 <= mo <= 12:
            exact_token = f"{GEDCOM_MONTHS[mo]} {y}"

    is_before = precision == "before" or core_low.startswith(("до ", "before "))
    is_after = precision == "after" or core_low.startswith(("после ", "after "))
    m_range = re.search(r"\b(1[5-9]\d{2}|20\d{2})\s*[–\-]\s*(1[5-9]\d{2}|20\d{2})\b", core)
    is_circa = precision == "circa" or core_low.startswith(("~", "ок.", "около ", "abt ", "прибл"))

    ged_date = None
    if is_before:
        m_y = re.search(r"\b(1[5-9]\d{2}|20\d{2})\b", core)
        target = exact_token or (m_y.group(1) if m_y else (str(year) if year else None))
        if target:
            ged_date = f"BEF {cal_prefix}{target}"
    elif is_after:
        m_y = re.search(r"\b(1[5-9]\d{2}|20\d{2})\b", core)
        target = exact_token or (m_y.group(1) if m_y else (str(year) if year else None))
        if target:
            ged_date = f"AFT {cal_prefix}{target}"
    elif exact_token and not m_range:
        ged_date = f"{'ABT ' if is_circa else ''}{cal_prefix}{exact_token}"
    elif m_range:
        y1, y2 = int(m_range.group(1)), int(m_range.group(2))
        ged_date = f"BET {cal_prefix}{y1} AND {cal_prefix}{y2}" if y1 < y2 else f"ABT {cal_prefix}{y1}"
    elif is_circa:
        m_y = re.search(r"\b(1[5-9]\d{2}|20\d{2})\b", core)
        target = m_y.group(1) if m_y else (str(year) if year else None)
        if target:
            ged_date = f"ABT {cal_prefix}{target}"
    elif year is not None:
        ged_date = f"{cal_prefix}{year}"
    else:
        m_y = re.search(r"\b(1[5-9]\d{2}|20\d{2})\b", core)
        if m_y:
            ged_date = f"{cal_prefix}{m_y.group(1)}"

    note = None
    if raw and ged_date and raw != str(year) and raw != ged_date:
        note = _clean_gedcom_line(raw)
    elif raw and not ged_date:
        note = _clean_gedcom_line(raw)
    return ged_date, note


def ensure_thumb(src_abs, thumb_name, base_dir=None):
    root = base_dir or BASE
    thumbs_dir = os.path.join(root, "site", "thumbs")
    os.makedirs(thumbs_dir, exist_ok=True)
    out_p = os.path.join(thumbs_dir, thumb_name)
    if not os.path.exists(out_p) or os.path.getmtime(src_abs) > os.path.getmtime(out_p):
        im = Image.open(src_abs)
        if im.mode in ("RGBA", "LA", "P"):
            bg = Image.new("RGB", im.size, (255, 255, 255))
            if im.mode == "P":
                im = im.convert("RGBA")
            bg.paste(im, mask=im.split()[-1] if im.mode in ("RGBA", "LA") else None)
            im = bg
        else:
            im = im.convert("RGB")
        im.thumbnail((420, 420), Image.Resampling.LANCZOS)
        im.save(out_p, "JPEG", quality=84, optimize=True)
    return out_p


def thumb_filename(rel_from_root):
    bn = os.path.basename(rel_from_root)
    stem, _ = os.path.splitext(bn)
    return f"{stem}.jpg"


def infer_tree_parents(selected, proband_id):
    """Ensure every selected person has a valid, acyclic tree_parent rooted at proband_id (so d3.stratify never fails)."""
    if not selected:
        return {}
    root_id = proband_id if proband_id in selected else sorted(selected.keys())[0]

    # Start with explicit tree_parent values that are valid & acyclic
    explicit = {}
    for pid, d in selected.items():
        tp = (d.get("site") or {}).get("tree_parent")
        if pid == root_id:
            explicit[pid] = None
        elif tp and tp in selected and tp != pid:
            explicit[pid] = tp

    # BFS upward from root_id along ancestor edges, then siblings, then spouses/children
    computed = {root_id: None}
    q = deque([root_id])

    # Pre-build adjacency from relations
    parents_map = {pid: [] for pid in selected}
    children_map = {pid: [] for pid in selected}
    siblings_map = {pid: [] for pid in selected}
    spouses_map = {pid: [] for pid in selected}
    for pid, d in selected.items():
        rels = d.get("relations") or {}
        for k in ("father", "mother"):
            t = rel_target_id(rels.get(k))
            if t in selected:
                if t not in parents_map[pid]:
                    parents_map[pid].append(t)
                if pid not in children_map[t]:
                    children_map[t].append(pid)
        for ch in rels.get("children") or []:
            t = rel_target_id(ch)
            if t in selected:
                if t not in children_map[pid]:
                    children_map[pid].append(t)
                if pid not in parents_map[t]:
                    parents_map[t].append(pid)
        for sb in rels.get("siblings") or []:
            t = rel_target_id(sb)
            if t in selected and t != pid:
                if t not in siblings_map[pid]:
                    siblings_map[pid].append(t)
                if pid not in siblings_map[t]:
                    siblings_map[t].append(pid)
        for sp in rels.get("spouses") or []:
            t = rel_target_id(sp)
            if t in selected and t != pid:
                if t not in spouses_map[pid]:
                    spouses_map[pid].append(t)
                if pid not in spouses_map[t]:
                    spouses_map[t].append(pid)

    # First respect explicit links connected to root
    changed = True
    while changed:
        changed = False
        for pid, tp in explicit.items():
            if pid not in computed and tp in computed:
                computed[pid] = tp
                q.append(pid)
                changed = True

    while q:
        cur = q.popleft()
        neighbors = parents_map[cur] + siblings_map[cur] + children_map[cur] + spouses_map[cur]
        for nxt in neighbors:
            if nxt not in computed:
                computed[nxt] = cur
                q.append(nxt)

    # Attach any disconnected nodes directly to root_id
    for pid in sorted(selected.keys()):
        if pid not in computed:
            computed[pid] = root_id

    return computed


def build_site_data(people, person_dirs, uncl, cfg, bloodline_only=False, public_only=False, embed=False, base_dir=None):
    root = base_dir or BASE
    cur_year = datetime.date.today().year
    priv_cfg = cfg.get("privacy") or {}
    cutoff_years = int(priv_cfg.get("living_cutoff_years", DEFAULT_LIVING_CUTOFF_YEARS))
    hide_non_redist = bool(priv_cfg.get("public_hide_non_redistributable_scans", True))

    selected = {}
    for pid, d in people.items():
        if bloodline_only and d["bloodline"]["scope"] in ("inlaw", "godparent"):
            continue
        selected[pid] = d

    proband_id = cfg.get("proband")
    if proband_id not in selected and selected:
        proband_id = sorted(selected.keys())[0]

    tree_parents = infer_tree_parents(selected, proband_id)

    persons_out = []
    records_out = []
    seen_rec_files = set()

    for pid in sorted(selected.keys()):
        d = selected[pid]
        rel_dir = person_dirs[pid]
        bl = d["bloodline"]
        kinship = SCOPE_TO_KINSHIP.get(bl["scope"], "ancestor_hyp")
        is_private = public_only and (
            d.get("privacy") in ("restricted", "family_only")
            or is_presumed_living(d, current_year=cur_year, cutoff_years=cutoff_years)
        )

        # Portrait
        portrait_out = None
        if d.get("portrait") and not is_private:
            p_abs = os.path.normpath(os.path.join(root, rel_dir, d["portrait"]))
            if os.path.exists(p_abs):
                p_rel = os.path.relpath(p_abs, root).replace("\\", "/")
                tname = thumb_filename(p_rel)
                ensure_thumb(p_abs, tname, base_dir=root)
                portrait_out = f"thumbs/{tname}" if embed else f"../{p_rel}"

        # Artifacts & gallery records
        arts_out = []
        for doc in d.get("docs") or []:
            img_out = None
            scan_hidden = False
            url_out = doc.get("url")
            if url_out and not str(url_out).startswith(("http://", "https://")):
                u_abs = os.path.normpath(os.path.join(root, rel_dir, url_out))
                url_out = f"../{os.path.relpath(u_abs, root).replace(os.sep, '/')}" if os.path.isfile(u_abs) else ""

            rel_from_root = None
            if doc.get("file"):
                f_abs = os.path.normpath(os.path.join(root, rel_dir, doc["file"]))
                rel_from_root = os.path.relpath(f_abs, root).replace("\\", "/")
            elif doc.get("ref"):
                f_abs = os.path.normpath(os.path.join(root, rel_dir, doc["ref"]))
                rel_from_root = os.path.relpath(f_abs, root).replace("\\", "/")

            can_show_scan = (not is_private) and (
                (not public_only) or (not hide_non_redist) or bool(doc.get("redistributable", False))
            )

            if rel_from_root and os.path.exists(os.path.join(root, rel_from_root)):
                ext = os.path.splitext(rel_from_root)[1].lower()
                is_img = ext in (".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp", ".tif", ".tiff")
                if is_img:
                    if can_show_scan:
                        tname = thumb_filename(rel_from_root)
                        ensure_thumb(os.path.join(root, rel_from_root), tname, base_dir=root)
                        img_out = f"thumbs/{tname}" if embed else f"../{rel_from_root}"
                        if not url_out:
                            url_out = img_out
                    else:
                        scan_hidden = True
                        if url_out and not str(url_out).startswith(("http://", "https://")):
                            url_out = ""
                elif can_show_scan and not url_out:
                    url_out = f"../{rel_from_root}"

                if is_img and doc.get("file") and doc.get("gallery", False) and can_show_scan:
                    if rel_from_root not in seen_rec_files:
                        seen_rec_files.add(rel_from_root)
                        records_out.append({
                            "id": doc["id"],
                            "title": doc["title"],
                            "ref": doc.get("archive_ref") or "",
                            "date": doc.get("date") or "",
                            "summary": doc.get("summary") or "",
                            "img": img_out,
                            "thumb": f"thumbs/{thumb_filename(rel_from_root)}",
                            "cat": doc.get("gallery_category", "archive"),
                        })

            arts_out.append({
                "id": doc.get("id") or "DOC",
                "title": doc.get("title") or "Документ",
                "ref": doc.get("archive_ref") or "",
                "date": doc.get("date") or "",
                "img": img_out,
                "url": url_out or "",
                "scan_hidden": scan_hidden,
            })

        b = d.get("birth") or {}
        de = d.get("death") or {}
        s_cfg = d.get("site") or {}

        # Auto-derive lifespan_label if omitted
        lifespan = d.get("lifespan_label")
        if not lifespan and not is_private:
            by, dy = b.get("year"), de.get("year")
            if by and dy:
                lifespan = f"{by}–{dy}"
            elif by and d["living"] == "living":
                lifespan = f"род. {by}"
            elif by:
                lifespan = f"род. {by}"

        # Auto-include standard filter groups
        groups = list(s_cfg.get("groups") or ["all"])
        if "all" not in groups:
            groups.insert(0, "all")
        if bl["scope"] == "direct" and "direct" not in groups:
            groups.append("direct")
        if d["status"] == "confirmed" and "confirmed" not in groups:
            groups.append("confirmed")
        if d["status"] in ("candidate", "hypothesis") and "candidates" not in groups:
            groups.append("candidates")

        # Auto-infer sib_mode for siblings without explicit site config
        sib_mode = s_cfg.get("sib_mode")
        if not sib_mode and kinship == "sibling":
            sib_mode = "sameRing"

        persons_out.append({
            "id": pid,
            "sex": d.get("sex", "U"),
            "name": d["name"].get("short") or d["name"]["full"],
            "full_label": d["name"]["full"],
            "orig_name": "; ".join(d["name"].get("as_written") or []) or d["name"]["full"],
            "branch": bl["branch"],
            "direct": bl["scope"] == "direct",
            "living": d["living"],
            "confirmed": d["status"] == "confirmed",
            "birth": None if is_private else b.get("year"),
            "death": None if is_private else de.get("year"),
            "end": None if is_private else (de.get("end_year") or de.get("year") or (cur_year if d["living"] == "living" else None)),
            "lifespan": "" if is_private else (lifespan or ""),
            "birth_text": "" if is_private else (b.get("date") or (str(b["year"]) if b.get("year") else "")),
            "death_text": "" if is_private else (de.get("date") or (str(de["year"]) if de.get("year") else "")),
            "place": "" if is_private else (b.get("place") or ""),
            "places_full": "" if is_private else (b.get("places_full") or b.get("place") or ""),
            "lat": None if is_private else b.get("lat"),
            "lon": None if is_private else b.get("lon"),
            "occupation": "" if is_private else (d.get("occupation") or ""),
            "relatives": "" if is_private else ((d.get("relations") or {}).get("summary") or ""),
            "notes": "" if is_private else (d.get("notes") or ""),
            "portrait": portrait_out,
            "artifacts": [] if is_private else arts_out,
            "groups": groups,
            "treeParent": tree_parents.get(pid),
            "treeDashed": bool(s_cfg.get("tree_dashed", d["status"] != "confirmed")),
            "kinship": kinship,
            "sibMode": sib_mode,
            "island": s_cfg.get("island"),
            "relLabel": bl.get("relation") or "",
        })

    # Reclassify candidates hanging off a sibling into sibling collateral branch
    by_id = {p["id"]: p for p in persons_out}
    for p in persons_out:
        if p["kinship"] != "ancestor_hyp":
            continue
        parent = by_id.get(p["treeParent"])
        while parent and parent["kinship"] == "ancestor_hyp":
            parent = by_id.get(parent["treeParent"])
        if parent and parent["kinship"] == "sibling":
            p["kinship"] = "sibling"

    # Unclassified gallery records
    for item in uncl.get("docs") or []:
        if not item.get("gallery", True) or not item.get("file"):
            continue
        if public_only and hide_non_redist and not bool(item.get("redistributable", False)):
            continue
        rel_from_root = f"unclassified/{item['file']}"
        if rel_from_root in seen_rec_files:
            continue
        f_abs = os.path.join(root, rel_from_root)
        if not os.path.exists(f_abs):
            continue
        ext = os.path.splitext(rel_from_root)[1].lower()
        if ext not in (".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp", ".tif", ".tiff"):
            continue
        seen_rec_files.add(rel_from_root)
        tname = thumb_filename(rel_from_root)
        ensure_thumb(f_abs, tname, base_dir=root)
        records_out.append({
            "id": item["id"],
            "title": item["title"],
            "ref": item.get("archive_ref") or "",
            "date": item.get("date") or "",
            "summary": item.get("summary") or "",
            "img": f"thumbs/{tname}" if embed else f"../{rel_from_root}",
            "thumb": f"thumbs/{tname}",
            "cat": item.get("gallery_category", "archive"),
        })

    records_out.sort(key=lambda r: (r["id"], r["img"]))

    rels_out = []
    seen_rels = set()
    for pid in sorted(selected.keys()):
        d = selected[pid]
        rels = d.get("relations") or {}
        for pkey in ("father", "mother"):
            pslug = rel_target_id(rels.get(pkey))
            if pslug and pslug in selected:
                st = rels[pkey].get("status", "single-source") if isinstance(rels[pkey], dict) else "single-source"
                k = (pslug, pid, "parent-of")
                if k not in seen_rels:
                    seen_rels.add(k)
                    rels_out.append({"a": pslug, "b": pid, "type": "parent-of", "status": st})
        for ch in rels.get("children") or []:
            cslug = rel_target_id(ch)
            if cslug and cslug in selected:
                st = ch.get("status", "single-source") if isinstance(ch, dict) else "single-source"
                k = (pid, cslug, "parent-of")
                if k not in seen_rels:
                    seen_rels.add(k)
                    rels_out.append({"a": pid, "b": cslug, "type": "parent-of", "status": st})
        for sp in rels.get("spouses") or []:
            sslug = rel_target_id(sp)
            if sslug and sslug in selected:
                st = sp.get("status", "single-source") if isinstance(sp, dict) else "single-source"
                k = (min(pid, sslug), max(pid, sslug), "spouse-of")
                if k not in seen_rels:
                    seen_rels.add(k)
                    rels_out.append({"a": min(pid, sslug), "b": max(pid, sslug), "type": "spouse-of", "status": st})
        for sb in rels.get("siblings") or []:
            bslug = rel_target_id(sb)
            if bslug and bslug in selected:
                st = sb.get("status", "single-source") if isinstance(sb, dict) else "single-source"
                k = (min(pid, bslug), max(pid, bslug), "sibling-of")
                if k not in seen_rels:
                    seen_rels.add(k)
                    rels_out.append({"a": min(pid, bslug), "b": max(pid, bslug), "type": "sibling-of", "status": st})

    direct_cnt = sum(1 for p in persons_out if p["direct"])
    nonblood_cnt = sum(1 for p in persons_out if p["kinship"] in ("inlaw", "godparent"))
    blood_cnt = len(persons_out) - nonblood_cnt

    groups_out = []
    for g in cfg.get("groups") or []:
        g2 = dict(g)
        g2["sub"] = str(g2.get("sub") or "").format(direct=direct_cnt, blood=blood_cnt, nonblood=nonblood_cnt)
        groups_out.append(g2)

    years_seen = [y for p in persons_out for y in (p["birth"], p["death"], p["end"]) if isinstance(y, int)]
    min_year = min(years_seen) if years_seen else cur_year - 100
    max_year = max(years_seen + [cur_year]) if years_seen else cur_year
    gens = [d["bloodline"].get("generation") for d in selected.values() if isinstance((d.get("bloodline") or {}).get("generation"), int)]
    max_gen = max(gens) if gens else None
    proband_person = selected.get(proband_id)
    proband_name = (proband_person["name"].get("short") or proband_person["name"]["full"]) if proband_person else cfg.get("title", "Семейный архив")

    letters_out = []
    for letter in cfg.get("letters") or []:
        href = letter.get("href") or ""
        if href.startswith(("http://", "https://")) or os.path.isfile(os.path.join(root, "site", href)):
            letters_out.append(letter)

    data = {
        "meta": {
            "title": cfg.get("title") or "Семейный архив",
            "subtitle": cfg.get("subtitle") or "",
            "bio": cfg.get("bio") or "",
            "proband": proband_id,
            "probandName": proband_name,
            "searchPlaceholder": cfg.get("search_placeholder") or "Поиск по ФИО, месту, году или архиву...",
            "minYear": min_year,
            "maxYear": max_year,
            "maxGen": max_gen,
            "publicMode": public_only,
        },
        "branches": cfg.get("branches") or {},
        "groups": groups_out,
        "persons": persons_out,
        "rels": rels_out,
        "records": records_out,
        "letters": letters_out,
        "reports": [
            name for name in ("report.html", "final-report.md")
            if os.path.isfile(os.path.join(root, "context", "artifacts", name))
        ],
    }
    counts = {
        "direct": direct_cnt,
        "blood": blood_cnt,
        "nonblood": nonblood_cnt,
        "total": len(persons_out),
        "records": len(records_out),
    }
    return data, counts


def render_html(template_path, out_path, data, counts):
    with open(template_path, encoding="utf-8") as f:
        doc = f.read()
    assert "__DATA_JSON__" in doc, f"__DATA_JSON__ placeholder missing in {template_path}"
    payload = json.dumps(data, ensure_ascii=False).replace("</", "<\\/")
    doc = doc.replace("__DATA_JSON__", payload, 1)
    doc = re.sub(r"(Только прямые · )\d+", rf"\g<1>{counts['direct']}", doc)
    doc = re.sub(r"(Кровный род · )\d+", rf"\g<1>{counts['blood']}", doc)
    doc = re.sub(r"(\+ Свойственники и крёстные · )\d+", rf"\g<1>{counts['total']}", doc)
    doc = re.sub(r"(Показать всех )\d+( персон)", rf"\g<1>{counts['total']}\g<2>", doc)
    doc = re.sub(r"(Все \()\d+(\))", rf"\g<1>{counts['records']}\g<2>", doc)
    doc = re.sub(r"(<p>)\d+( верифицированн)", rf"\g<1>{counts['records']}\g<2>", doc)
    with open(out_path, "w", encoding="utf-8") as f:
        f.write(doc)


def build_gedcom(people, out_path, public_only=False, bloodline_only=False, cutoff_years=DEFAULT_LIVING_CUTOFF_YEARS):
    cur_year = datetime.date.today().year
    confirmed = {}
    for s, d in people.items():
        if d["status"] != "confirmed":
            continue
        if bloodline_only and d["bloodline"]["scope"] in ("inlaw", "godparent"):
            continue
        confirmed[s] = d
    slug_to_gid = {s: f"@I{i+1}@" for i, s in enumerate(sorted(confirmed.keys()))}

    lines = [
        "0 HEAD",
        "1 SOUR DREVO",
        "2 NAME Drevo — Семейный архив (Person-Bundle YAML)",
        "1 GEDC",
        "2 VERS 5.5.1",
        "2 FORM LINEAGE-LINKED",
        "1 CHAR UTF-8",
        "1 LANG Russian",
    ]

    fams = {}
    for slug, d in sorted(confirmed.items()):
        rels = d.get("relations") or {}
        f_s = rel_target_id(rels.get("father"))
        m_s = rel_target_id(rels.get("mother"))
        if (f_s in confirmed) or (m_s in confirmed):
            key = (f_s if f_s in confirmed else None, m_s if m_s in confirmed else None)
            fams.setdefault(key, {"children": set()})["children"].add(slug)
        for sp in rels.get("spouses") or []:
            sp_s = rel_target_id(sp)
            if sp_s in confirmed:
                key = (slug, sp_s) if d["sex"] == "M" else (sp_s, slug)
                fams.setdefault(key, {"children": set()})

    has_parent_fam = set()
    for fdata in fams.values():
        has_parent_fam.update(fdata["children"])

    sib_adj = {s: set() for s in confirmed}
    for slug, d in confirmed.items():
        for sb in (d.get("relations") or {}).get("siblings") or []:
            sb_s = rel_target_id(sb)
            if sb_s in confirmed and sb_s != slug:
                sib_adj[slug].add(sb_s)
                sib_adj[sb_s].add(slug)

    visited_sibs = set()
    sib_fams = []
    for slug in sorted(confirmed):
        if slug in visited_sibs or not sib_adj[slug]:
            continue
        comp = set()
        stack = [slug]
        while stack:
            cur = stack.pop()
            if cur in comp:
                continue
            comp.add(cur)
            stack.extend(sib_adj[cur] - comp)
        visited_sibs.update(comp)
        if any(member not in has_parent_fam for member in comp):
            sib_fams.append(sorted(comp))

    fam_list = []
    child_to_fams = {s: [] for s in confirmed}
    spouse_to_fams = {s: [] for s in confirmed}
    fam_idx = 0
    for key, fdata in sorted(fams.items(), key=lambda x: (x[0][0] or "", x[0][1] or "")):
        fam_idx += 1
        fid = f"@F{fam_idx}@"
        husb, wife = key
        chs = sorted(fdata["children"])
        fam_list.append((fid, husb, wife, chs))
        if husb:
            spouse_to_fams[husb].append(fid)
        if wife:
            spouse_to_fams[wife].append(fid)
        for ch in chs:
            child_to_fams[ch].append(fid)

    for chs in sib_fams:
        fam_idx += 1
        fid = f"@F{fam_idx}@"
        fam_list.append((fid, None, None, chs))
        for ch in chs:
            child_to_fams[ch].append(fid)

    sources = {}

    def register_sour(doc):
        sref = _sour_xref(doc.get("id"))
        if sref and sref not in sources:
            sources[sref] = doc
        return sref

    def find_marriage_docs(husb, wife):
        if not (husb and wife):
            return []
        h_docs = {doc.get("id"): doc for doc in (confirmed[husb].get("docs") or []) if doc.get("type") == "marriage_cert" and doc.get("id")}
        w_docs = {doc.get("id"): doc for doc in (confirmed[wife].get("docs") or []) if doc.get("type") == "marriage_cert" and doc.get("id")}
        return [h_docs[did] for did in sorted(set(h_docs) & set(w_docs))]

    for slug, d in sorted(confirmed.items()):
        gid = slug_to_gid[slug]
        is_priv = public_only and (
            d.get("privacy") in ("restricted", "family_only")
            or is_presumed_living(d, current_year=cur_year, cutoff_years=cutoff_years)
        )
        full = d["name"]["full"]
        parts = full.split()
        gname = f"{' '.join(parts[1:])} /{parts[0]}/" if len(parts) >= 2 else full
        lines.append(f"0 {gid} INDI")
        lines.append(f"1 REFN {slug}")
        lines.append(f"1 NAME {gname}")
        if d.get("sex") in ("M", "F"):
            lines.append(f"1 SEX {d['sex']}")
        if is_priv:
            lines.append("1 RESN privacy")
            lines.append("1 NOTE Приватные данные скрыты (living/restricted).")
        else:
            b = d.get("birth") or {}
            b_date, b_note = format_gedcom_date(b)
            birth_sours, death_sours, indi_sours = [], [], []
            for doc in d.get("docs") or []:
                sref = register_sour(doc)
                if not sref:
                    continue
                if sref not in indi_sours:
                    indi_sours.append(sref)
                if doc.get("type") == "birth_cert" and sref not in birth_sours:
                    birth_sours.append(sref)
                elif doc.get("type") == "death_cert" and sref not in death_sours:
                    death_sours.append(sref)

            if b_date or b.get("place") or b_note:
                lines.append("1 BIRT")
                if b_date:
                    lines.append(f"2 DATE {b_date}")
                if b.get("place"):
                    lines.append(f"2 PLAC {_clean_gedcom_line(b['place'])}")
                if b_note:
                    lines.append(f"2 NOTE {b_note}")
                for sref in birth_sours:
                    lines.append(f"2 SOUR {sref}")

            de = d.get("death") or {}
            d_date, d_note = format_gedcom_date(de)
            if d_date or de.get("place") or d_note or d.get("living") == "deceased":
                if d_date or de.get("place") or d_note:
                    lines.append("1 DEAT")
                    if d_date:
                        lines.append(f"2 DATE {d_date}")
                    if de.get("place"):
                        lines.append(f"2 PLAC {_clean_gedcom_line(de['place'])}")
                    if d_note:
                        lines.append(f"2 NOTE {d_note}")
                    for sref in death_sours:
                        lines.append(f"2 SOUR {sref}")
                elif d.get("living") == "deceased":
                    lines.append("1 DEAT Y")

            if d.get("occupation"):
                lines.append(f"1 OCCU {_clean_gedcom_line(d['occupation'])}")

            for sref in indi_sours:
                lines.append(f"1 SOUR {sref}")

        for fid in child_to_fams[slug]:
            lines.append(f"1 FAMC {fid}")
        for fid in spouse_to_fams[slug]:
            lines.append(f"1 FAMS {fid}")

        if not child_to_fams[slug] and not spouse_to_fams[slug]:
            tp = (d.get("site") or {}).get("tree_parent")
            if tp and tp in slug_to_gid:
                scope = (d.get("bloodline") or {}).get("scope")
                rela = "Godparent" if scope == "godparent" else "Associate"
                lines.append(f"1 ASSO {slug_to_gid[tp]}")
                lines.append(f"2 RELA {rela}")

    for fid, husb, wife, chs in fam_list:
        lines.append(f"0 {fid} FAM")
        if husb:
            lines.append(f"1 HUSB {slug_to_gid[husb]}")
        if wife:
            lines.append(f"1 WIFE {slug_to_gid[wife]}")
        for ch in chs:
            lines.append(f"1 CHIL {slug_to_gid[ch]}")
        if husb and wife:
            h_priv = public_only and (
                confirmed[husb].get("privacy") in ("restricted", "family_only")
                or is_presumed_living(confirmed[husb], current_year=cur_year, cutoff_years=cutoff_years)
            )
            w_priv = public_only and (
                confirmed[wife].get("privacy") in ("restricted", "family_only")
                or is_presumed_living(confirmed[wife], current_year=cur_year, cutoff_years=cutoff_years)
            )
            if not (h_priv or w_priv):
                mdocs = find_marriage_docs(husb, wife)
                if mdocs:
                    m_date, m_note = format_gedcom_date({"date": mdocs[0].get("date")})
                    lines.append("1 MARR")
                    if m_date:
                        lines.append(f"2 DATE {m_date}")
                    if m_note:
                        lines.append(f"2 NOTE {m_note}")
                    for md in mdocs:
                        sref = register_sour(md)
                        if sref:
                            lines.append(f"2 SOUR {sref}")

    for sref in sorted(sources):
        doc = sources[sref]
        lines.append(f"0 {sref} SOUR")
        lines.append(f"1 TITL {_clean_gedcom_line(doc.get('title') or doc.get('id'))}")
        if doc.get("archive_ref"):
            lines.append(f"1 PUBL {_clean_gedcom_line(doc['archive_ref'])}")
        note_parts = []
        if doc.get("date"):
            note_parts.append(f"Дата: {doc['date']}")
        if doc.get("url") and str(doc["url"]).startswith(("http://", "https://")):
            note_parts.append(f"URL: {doc['url']}")
        if note_parts:
            lines.append(f"1 NOTE {_clean_gedcom_line(' | '.join(note_parts))}")

    lines.append("0 TRLR")
    with open(out_path, "w", encoding="utf-8") as f:
        f.write("\n".join(lines) + "\n")
    return len(confirmed), len(fam_list)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--bloodline", action="store_true", help="Включить только кровный род")
    ap.add_argument("--public", action="store_true", help="Скрыть данные живых и неперепубликуемые сканы")
    ap.add_argument("--gedcom-only", action="store_true", help="Пересобрать только family.ged")
    args = ap.parse_args()

    errors, warnings, people, person_dirs, uncl = validate()
    if errors:
        print(f"ABORT: {len(errors)} validation errors found. Run scripts/validate.py first.")
        for e in errors[:10]:
            print("  ERROR:", e)
        sys.exit(1)

    with open(os.path.join(BASE, "archive.yaml"), encoding="utf-8") as f:
        cfg = yaml.safe_load(f)
    cutoff_years = int((cfg.get("privacy") or {}).get("living_cutoff_years", DEFAULT_LIVING_CUTOFF_YEARS))

    template_path = os.path.join(BASE, "site", "template.html")
    if args.gedcom_only or not os.path.isfile(template_path):
        n_indi, n_fam = build_gedcom(
            people, os.path.join(BASE, "family.ged"),
            public_only=args.public, bloodline_only=args.bloodline, cutoff_years=cutoff_years,
        )
        print(f"BUILD COMPLETE: family.ged (INDI={n_indi}, FAM={n_fam})")
        return

    data_idx, counts = build_site_data(people, person_dirs, uncl, cfg, bloodline_only=args.bloodline, public_only=args.public, embed=False)
    render_html(template_path, os.path.join(BASE, "site", "index.html"), data_idx, counts)

    data_emb, _ = build_site_data(people, person_dirs, uncl, cfg, bloodline_only=args.bloodline, public_only=args.public, embed=True)
    render_html(template_path, os.path.join(BASE, "site", "embed-preview.html"), data_emb, counts)

    n_indi, n_fam = build_gedcom(
        people, os.path.join(BASE, "family.ged"),
        public_only=args.public, bloodline_only=args.bloodline, cutoff_years=cutoff_years,
    )
    mode_tag = " [PUBLIC]" if args.public else ""
    print(
        f"BUILD COMPLETE{mode_tag}: site/index.html + site/embed-preview.html "
        f"(total={counts['total']}, direct={counts['direct']}, blood={counts['blood']}, records={counts['records']}), "
        f"family.ged (INDI={n_indi}, FAM={n_fam})"
    )


if __name__ == "__main__":
    main()
