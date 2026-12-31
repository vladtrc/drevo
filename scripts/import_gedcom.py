#!/usr/bin/env python3
"""Import a GEDCOM 5.5.1 (.ged) file into Person-Bundle YAML folders (/people/<surname>/<slug>/data.yaml)."""
import argparse
from collections import Counter, deque
import datetime
import os
from pathlib import Path
import re
import shutil
import sys
import yaml

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from validate import BASE, DEFAULT_LIVING_CUTOFF_YEARS

TRANSLIT = {
    "а": "a", "б": "b", "в": "v", "г": "g", "д": "d", "е": "e", "ё": "e",
    "ж": "zh", "з": "z", "и": "i", "й": "y", "к": "k", "л": "l", "м": "m",
    "н": "n", "о": "o", "п": "p", "р": "r", "с": "s", "т": "t", "у": "u",
    "ф": "f", "х": "kh", "ц": "ts", "ч": "ch", "ш": "sh", "щ": "shch",
    "ъ": "", "ы": "y", "ь": "", "э": "e", "ю": "yu", "я": "ya",
    "і": "i", "ї": "yi", "є": "ye", "ґ": "g",
}

MONTH_MAP = {
    "JAN": "01", "FEB": "02", "MAR": "03", "APR": "04", "MAY": "05", "JUN": "06",
    "JUL": "07", "AUG": "08", "SEP": "09", "OCT": "10", "NOV": "11", "DEC": "12",
}

BRANCH_PALETTE = ["#385a8a", "#b87429", "#3c7250", "#7a496b", "#4d7c8a", "#9c524b"]


def slugify(text, fallback="unknown"):
    out = []
    for ch in str(text or "").casefold():
        if ch in TRANSLIT:
            out.append(TRANSLIT[ch])
        elif ch.isascii() and ch.isalnum():
            out.append(ch)
        else:
            out.append("-")
    s = re.sub(r"-+", "-", "".join(out)).strip("-")
    return s or fallback


def parse_gedcom_date(raw):
    """Parse GEDCOM DATE string into {year, date, calendar, precision}."""
    if not raw:
        return {}
    s = raw.strip()
    calendar = "gregorian"
    if "@#DJULIAN@" in s.upper():
        calendar = "julian"
        s = re.sub(r"@#DJULIAN@\s*", "", s, flags=re.I).strip()

    precision = "year"
    upper = s.upper()
    if upper.startswith("ABT ") or upper.startswith("EST ") or upper.startswith("CAL "):
        precision = "circa"
        body = s[4:].strip()
    elif upper.startswith("BEF "):
        precision = "before"
        body = s[4:].strip()
    elif upper.startswith("AFT "):
        precision = "after"
        body = s[4:].strip()
    elif upper.startswith("BET ") and " AND " in upper:
        precision = "range"
        body = s
    else:
        body = s

    years = re.findall(r"\b(\d{4})\b", body)
    year = int(years[0]) if years else None

    m_full = re.match(r"^(\d{1,2})\s+([A-Z]{3})\s+(\d{4})$", body.upper())
    m_ym = re.match(r"^([A-Z]{3})\s+(\d{4})$", body.upper())
    formatted_date = raw.strip()
    if m_full and m_full.group(2) in MONTH_MAP:
        da = int(m_full.group(1))
        mo = MONTH_MAP[m_full.group(2)]
        yr = int(m_full.group(3))
        year = yr
        if precision == "year":
            precision = "exact"
        formatted_date = f"{da:02d}.{mo}.{yr}" + (" ст. ст." if calendar == "julian" else "")
    elif m_ym and m_ym.group(1) in MONTH_MAP:
        mo = MONTH_MAP[m_ym.group(1)]
        yr = int(m_ym.group(2))
        year = yr
        if precision == "year":
            precision = "month"
        formatted_date = f"{yr}-{mo}" + (" ст. ст." if calendar == "julian" else "")
    elif precision == "circa" and year:
        formatted_date = f"~{year}"
    elif precision == "before" and year:
        formatted_date = f"до {year}"
    elif precision == "after" and year:
        formatted_date = f"после {year}"
    elif precision == "range" and len(years) >= 2:
        formatted_date = f"{years[0]}–{years[1]}"
    elif year:
        formatted_date = str(year)

    res = {"calendar": calendar, "precision": precision}
    if year is not None:
        res["year"] = year
    if formatted_date:
        res["date"] = formatted_date
    return res


def parse_gedcom_name(raw_name):
    """Parse GEDCOM 'Given Patronymic /Surname/' into structured name fields."""
    raw = str(raw_name or "").strip()
    m = re.search(r"/([^/]*)/", raw)
    surname = m.group(1).strip() if m else ""
    before_after = re.sub(r"/[^/]*/", " ", raw)
    rest = " ".join(before_after.split()).strip()
    parts = rest.split()
    given = parts[0] if parts else ""
    patronymic = " ".join(parts[1:]) if len(parts) > 1 else ""
    full = " ".join(x for x in (surname, given, patronymic) if x).strip() or raw or "Неизвестный"
    short = " ".join(x for x in (given, surname) if x).strip() or full
    res = {"full": full, "short": short}
    if surname:
        res["surname"] = surname
    if given:
        res["given"] = given
    if patronymic:
        res["patronymic"] = patronymic
    return res


def read_gedcom_lines(path):
    raw_bytes = Path(path).read_bytes()
    for enc in ("utf-8-sig", "utf-8", "cp1251"):
        try:
            text = raw_bytes.decode(enc)
            break
        except UnicodeDecodeError:
            continue
    else:
        text = raw_bytes.decode("utf-8", errors="replace")
    return text.splitlines()


def parse_gedcom(path):
    indis = {}
    fams = {}
    sours = {}
    cur_type = None
    cur_id = None
    cur_sub = None
    cur_record = None

    for line in read_gedcom_lines(path):
        line = line.strip()
        if not line:
            continue
        m = re.match(r"^(\d+)\s+(?:(@[^@]+@)\s+)?([A-Z0-9_]+)(?:\s+(.*))?$", line)
        if not m:
            continue
        level = int(m.group(1))
        xref = m.group(2)
        tag = m.group(3)
        val = (m.group(4) or "").strip()

        if level == 0:
            cur_sub = None
            if tag == "INDI" and xref:
                cur_type, cur_id = "INDI", xref
                cur_record = {
                    "xref": xref, "refn": None, "names": [], "sex": "U",
                    "birth": {}, "death": {}, "has_death": False,
                    "occu": [], "notes": [], "famc": [], "fams": [], "sours": [],
                }
                indis[xref] = cur_record
            elif tag == "FAM" and xref:
                cur_type, cur_id = "FAM", xref
                cur_record = {"xref": xref, "husb": None, "wife": None, "chil": [], "marr": {}}
                fams[xref] = cur_record
            elif tag == "SOUR" and xref:
                cur_type, cur_id = "SOUR", xref
                cur_record = {"xref": xref, "titl": "", "publ": "", "note": ""}
                sours[xref] = cur_record
            else:
                cur_type, cur_id, cur_record = None, None, None
            continue

        if not cur_record:
            continue

        if cur_type == "INDI":
            if level == 1:
                cur_sub = tag
                if tag == "NAME":
                    cur_record["names"].append(val)
                elif tag == "SEX" and val in ("M", "F", "U"):
                    cur_record["sex"] = val
                elif tag == "REFN" and val:
                    cur_record["refn"] = val
                elif tag == "DEAT":
                    cur_record["has_death"] = True
                elif tag == "OCCU" and val:
                    cur_record["occu"].append(val)
                elif tag == "NOTE" and val:
                    cur_record["notes"].append(val)
                elif tag == "FAMC" and val:
                    cur_record["famc"].append(val)
                elif tag == "FAMS" and val:
                    cur_record["fams"].append(val)
                elif tag == "SOUR" and val:
                    cur_record["sours"].append(val)
            elif level == 2:
                if cur_sub == "BIRT":
                    if tag == "DATE":
                        cur_record["birth"].update(parse_gedcom_date(val))
                    elif tag == "PLAC":
                        cur_record["birth"]["place"] = val
                    elif tag == "SOUR" and val:
                        cur_record["sours"].append(val)
                elif cur_sub == "DEAT":
                    if tag == "DATE":
                        cur_record["death"].update(parse_gedcom_date(val))
                    elif tag == "PLAC":
                        cur_record["death"]["place"] = val
                    elif tag == "SOUR" and val:
                        cur_record["sours"].append(val)
                elif cur_sub == "NOTE" and tag in ("CONT", "CONC"):
                    if cur_record["notes"]:
                        sep = "\n" if tag == "CONT" else ""
                        cur_record["notes"][-1] += sep + val
        elif cur_type == "FAM":
            if level == 1:
                cur_sub = tag
                if tag == "HUSB":
                    cur_record["husb"] = val
                elif tag == "WIFE":
                    cur_record["wife"] = val
                elif tag == "CHIL":
                    cur_record["chil"].append(val)
            elif level == 2 and cur_sub == "MARR":
                if tag == "DATE":
                    cur_record["marr"]["date"] = val
                elif tag == "PLAC":
                    cur_record["marr"]["place"] = val
        elif cur_type == "SOUR":
            if level == 1:
                if tag == "TITL":
                    cur_record["titl"] = val
                elif tag == "PUBL":
                    cur_record["publ"] = val
                elif tag == "NOTE":
                    cur_record["note"] = val

    return indis, fams, sours


def import_gedcom(ged_path, base_dir=None, clear_demo=False, proband_name=None, title=None):
    root = Path(base_dir or BASE)
    indis, fams, sours = parse_gedcom(ged_path)
    if not indis:
        raise ValueError(f"В файле {ged_path} не найдено ни одной записи INDI.")

    # Build clean unique slugs
    used_slugs = set()
    xref_to_slug = {}
    parsed_names = {}
    for xref, rec in sorted(indis.items()):
        nm = parse_gedcom_name(rec["names"][0] if rec["names"] else "")
        parsed_names[xref] = nm
        if rec["refn"] and re.match(r"^[a-z0-9]+(-[a-z0-9]+)*$", rec["refn"]):
            cand = rec["refn"]
        else:
            sur = slugify(nm.get("surname") or "person")
            giv = slugify(nm.get("given") or "x")
            yr = rec["birth"].get("year")
            cand = f"{sur}-{giv}-{yr}" if yr else f"{sur}-{giv}"
        slug = cand
        i = 2
        while slug in used_slugs:
            slug = f"{cand}-{i}"
            i += 1
        used_slugs.add(slug)
        xref_to_slug[xref] = slug

    # Build relation maps by slug
    father_of = {}
    mother_of = {}
    children_of = {s: [] for s in used_slugs}
    spouses_of = {s: [] for s in used_slugs}
    siblings_of = {s: [] for s in used_slugs}

    for fam in fams.values():
        h = xref_to_slug.get(fam["husb"])
        w = xref_to_slug.get(fam["wife"])
        chs = [xref_to_slug[c] for c in fam["chil"] if c in xref_to_slug]
        if h and w:
            if w not in spouses_of[h]:
                spouses_of[h].append(w)
            if h not in spouses_of[w]:
                spouses_of[w].append(h)
        for ch in chs:
            if h:
                father_of.setdefault(ch, h)
                if ch not in children_of[h]:
                    children_of[h].append(ch)
            if w:
                mother_of.setdefault(ch, w)
                if ch not in children_of[w]:
                    children_of[w].append(ch)
        if len(chs) > 1:
            for a in chs:
                for b in chs:
                    if a != b and b not in siblings_of[a]:
                        siblings_of[a].append(b)

    slug_to_xref = {v: k for k, v in xref_to_slug.items()}

    def score_proband(s):
        has_parents = 1 if (s in father_of or s in mother_of) else 0
        no_children = 1 if not children_of[s] else 0
        by = indis[slug_to_xref[s]]["birth"].get("year") or 0
        return (has_parents, no_children, by, s)

    proband_slug = None
    if proband_name:
        needle = proband_name.casefold().replace("ё", "е")
        matches = [
            s for s in sorted(used_slugs)
            if needle in parsed_names[slug_to_xref[s]]["full"].casefold().replace("ё", "е")
        ]
        if matches:
            proband_slug = max(matches, key=score_proband)
    if not proband_slug:
        proband_slug = max(used_slugs, key=score_proband)

    # Trace direct ancestors and generations from proband
    gen_of = {proband_slug: 1}
    direct_set = {proband_slug}
    q = deque([proband_slug])
    while q:
        cur = q.popleft()
        for par in (father_of.get(cur), mother_of.get(cur)):
            if par and par not in gen_of:
                gen_of[par] = gen_of[cur] + 1
                direct_set.add(par)
                q.append(par)

    # Determine branches (prefer grandparents' surnames, fallback to top surnames)
    p_father = father_of.get(proband_slug)
    p_mother = mother_of.get(proband_slug)
    gp_seeds = []
    for parent in (p_father, p_mother):
        if parent:
            for gp in (father_of.get(parent), mother_of.get(parent)):
                if gp:
                    gp_seeds.append(gp)

    branch_cfg = {}
    branch_of = {proband_slug: "proband"}

    def register_branch(person_slug):
        nm = parsed_names[slug_to_xref[person_slug]]
        raw_sur = nm.get("surname") or nm["full"].split()[0]
        bkey = slugify(raw_sur, fallback="rod")
        if bkey == "proband":
            bkey = "main"
        if bkey not in branch_cfg:
            idx = len(branch_cfg)
            branch_cfg[bkey] = {
                "name": raw_sur,
                "sub": indis[slug_to_xref[person_slug]]["birth"].get("place") or "Родовая ветвь",
                "color": BRANCH_PALETTE[idx % len(BRANCH_PALETTE)],
            }
        return bkey

    # Assign branches downward/upward from grandparent seeds (or parents)
    seeds = gp_seeds if gp_seeds else [p for p in (p_father, p_mother) if p]
    for seed in seeds:
        bkey = register_branch(seed)
        branch_of[seed] = bkey
        sq = deque([seed])
        while sq:
            cur = sq.popleft()
            for par in (father_of.get(cur), mother_of.get(cur)):
                if par and par not in branch_of:
                    branch_of[par] = bkey
                    sq.append(par)
    if p_father and p_father not in branch_of:
        branch_of[p_father] = branch_of.get(father_of.get(p_father)) or register_branch(p_father)
    if p_mother and p_mother not in branch_of:
        branch_of[p_mother] = branch_of.get(father_of.get(p_mother)) or register_branch(p_mother)

    # Ensure at least 1 branch exists
    if not branch_cfg:
        register_branch(proband_slug)
    default_branch = next(iter(branch_cfg.keys()))

    # Propagate branches to siblings/spouses/others
    changed = True
    while changed:
        changed = False
        for s in sorted(used_slugs):
            if s in branch_of:
                continue
            for rel in (
                [father_of.get(s), mother_of.get(s)]
                + siblings_of[s]
                + children_of[s]
                + spouses_of[s]
            ):
                if rel and rel in branch_of and branch_of[rel] != "proband":
                    branch_of[s] = branch_of[rel]
                    changed = True
                    break
    for s in used_slugs:
        branch_of.setdefault(s, default_branch)

    # Prepare people/ directory
    people_root = root / "people"
    if clear_demo and people_root.exists():
        shutil.rmtree(people_root)
    people_root.mkdir(parents=True, exist_ok=True)

    cur_year = datetime.date.today().year
    written = 0

    for s in sorted(used_slugs):
        rec = indis[slug_to_xref[s]]
        nm = parsed_names[slug_to_xref[s]]
        by = rec["birth"].get("year")
        dy = rec["death"].get("year")
        has_death = rec["has_death"] or dy is not None or bool(rec["death"])
        if has_death or (by is not None and by < cur_year - DEFAULT_LIVING_CUTOFF_YEARS):
            living = "deceased"
            privacy = "public"
        else:
            living = "living" if (by is not None and by >= cur_year - 95) else "unknown"
            privacy = "restricted"

        if s in direct_set:
            scope = "direct"
        elif any(sb in direct_set for sb in siblings_of[s]) or (father_of.get(s) in direct_set) or (mother_of.get(s) in direct_set):
            scope = "blood_sibling"
        else:
            scope = "inlaw"

        rels = {}
        if father_of.get(s):
            rels["father"] = father_of[s]
        if mother_of.get(s):
            rels["mother"] = mother_of[s]
        if spouses_of[s]:
            rels["spouses"] = sorted(spouses_of[s])
        if children_of[s]:
            rels["children"] = sorted(children_of[s])
        if siblings_of[s]:
            rels["siblings"] = sorted(siblings_of[s])

        docs = []
        seen_sours = set()
        for idx_s, sref in enumerate(rec["sours"], 1):
            if sref in seen_sours or sref not in sours:
                continue
            seen_sours.add(sref)
            so = sours[sref]
            doc_id = re.sub(r"[^A-Za-z0-9_-]", "", sref) or f"S-{idx_s}"
            doc_obj = {
                "id": doc_id,
                "title": so["titl"] or f"Источник {doc_id}",
                "type": "archive_dossier",
                "redistributable": False,
            }
            if so["publ"]:
                doc_obj["archive_ref"] = so["publ"]
            if so["note"]:
                doc_obj["summary"] = so["note"]
                m_url = re.search(r"https?://\S+", so["note"])
                if m_url:
                    doc_obj["url"] = m_url.group(0).rstrip(".,;)")
            docs.append(doc_obj)

        person_doc = {
            "id": s,
            "name": nm,
            "sex": rec["sex"],
            "living": living,
            "privacy": privacy,
            "bloodline": {
                "scope": scope,
                "branch": branch_of[s],
                **({"generation": gen_of[s]} if s in gen_of else {}),
            },
            "status": "confirmed",
        }
        if rec["birth"]:
            person_doc["birth"] = rec["birth"]
        if rec["death"]:
            person_doc["death"] = rec["death"]
        if rec["occu"]:
            person_doc["occupation"] = "; ".join(rec["occu"])
        if rels:
            person_doc["relations"] = rels
        if docs:
            person_doc["docs"] = docs
        if rec["notes"]:
            person_doc["notes"] = "\n".join(rec["notes"])

        sur_folder = slugify(nm.get("surname") or branch_of[s], fallback="other")
        pdir = people_root / sur_folder / s
        pdir.mkdir(parents=True, exist_ok=True)
        (pdir / "data.yaml").write_text(
            yaml.safe_dump(person_doc, sort_keys=False, allow_unicode=True, width=110),
            encoding="utf-8",
        )
        written += 1

    # Write updated archive.yaml
    proband_full = parsed_names[slug_to_xref[proband_slug]]["full"]
    proband_sur = parsed_names[slug_to_xref[proband_slug]].get("surname") or proband_full.split()[0]
    cfg = {
        "archive_version": "2.1",
        "title": title or f"Древо семьи {proband_sur}",
        "subtitle": f"Импортировано из {Path(ged_path).name}",
        "bio": f"Архив построен вокруг {proband_full}. Проверьте ветки, добавьте координаты мест и архивные источники.",
        "proband": proband_slug,
        "search_placeholder": f"{proband_sur}, год, место...",
        "privacy": {
            "living_cutoff_years": DEFAULT_LIVING_CUTOFF_YEARS,
            "public_hide_non_redistributable_scans": True,
        },
        "branches": branch_cfg,
        "groups": [
            {"section": None, "id": "all", "title": "Все персоны архива", "sub": "Полный архив: кровный род ({blood}) + свойственники ({nonblood})"},
            {"section": "Фокус по роду", "id": "direct", "title": "Только прямые предки", "sub": "{direct} прямых предков"},
            {"section": "Фокус по роду", "id": "confirmed", "title": "Подтверждённые персоны", "sub": "Все подтверждённые карточки"},
            {"section": "Фокус по роду", "id": "candidates", "title": "Кандидаты и гипотезы", "sub": "Зацепки на проверку"},
        ],
        "letters": [],
    }
    (root / "archive.yaml").write_text(
        yaml.safe_dump(cfg, sort_keys=False, allow_unicode=True, width=110),
        encoding="utf-8",
    )

    if clear_demo:
        uncl_dir = root / "unclassified"
        if uncl_dir.exists():
            shutil.rmtree(uncl_dir)
        uncl_dir.mkdir(parents=True, exist_ok=True)
        (uncl_dir / "index.yaml").write_text("docs: []\n", encoding="utf-8")

    return written, proband_slug, list(branch_cfg.keys())


def main():
    ap = argparse.ArgumentParser(description="Импорт GEDCOM 5.5.1 в Person-Bundle YAML.")
    ap.add_argument("gedcom_path", help="Путь к файлу .ged")
    ap.add_argument("--clear-demo", action="store_true", help="Очистить people/ и unclassified/ перед импортом")
    ap.add_argument("--proband-name", help="Подстрока ФИО пробанда (центра древа)")
    ap.add_argument("--title", help="Название архива")
    args = ap.parse_args()

    if not os.path.isfile(args.gedcom_path):
        sys.exit(f"Файл не найден: {args.gedcom_path}")

    written, proband_slug, branches = import_gedcom(
        args.gedcom_path, clear_demo=args.clear_demo, proband_name=args.proband_name, title=args.title
    )
    print(f"Импортировано персон: {written}")
    print(f"Пробанд: {proband_slug}")
    print(f"Ветви: {', '.join(branches)}")
    print("Дальше выполните: make check && make build")


if __name__ == "__main__":
    main()
