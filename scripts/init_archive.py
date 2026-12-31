#!/usr/bin/env python3
"""Interactive (or CLI) initializer: clears the demo family and scaffolds a fresh personal archive."""
import argparse
import os
from pathlib import Path
import shutil
import subprocess
import sys
import yaml

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from import_gedcom import BRANCH_PALETTE, slugify
from validate import BASE, DEFAULT_LIVING_CUTOFF_YEARS


def prompt(text, default=None):
    suffix = f" [{default}]" if default else ""
    val = input(f"{text}{suffix}: ").strip()
    return val or (default or "")


def init_archive(base_dir, title, proband_full, proband_sex, proband_year, proband_place, branches_spec, build_after=True):
    root = Path(base_dir)
    people_dir = root / "people"
    uncl_dir = root / "unclassified"
    thumbs_dir = root / "site" / "thumbs"

    if people_dir.exists():
        shutil.rmtree(people_dir)
    people_dir.mkdir(parents=True, exist_ok=True)
    if uncl_dir.exists():
        shutil.rmtree(uncl_dir)
    uncl_dir.mkdir(parents=True, exist_ok=True)
    (uncl_dir / "index.yaml").write_text("docs: []\n", encoding="utf-8")
    if thumbs_dir.exists():
        shutil.rmtree(thumbs_dir)

    parts = proband_full.split()
    surname = parts[0] if parts else "Family"
    given = parts[1] if len(parts) > 1 else surname
    patronymic = " ".join(parts[2:]) if len(parts) > 2 else ""

    sur_slug = slugify(surname, "family")
    giv_slug = slugify(given, "proband")
    proband_id = f"{sur_slug}-{giv_slug}-{proband_year}" if proband_year else f"{sur_slug}-{giv_slug}"

    branches = {}
    for idx, item in enumerate(branches_spec):
        bname = item["name"].strip()
        bsub = item.get("sub", "").strip() or "Родовая ветвь"
        bkey = slugify(bname.split()[0], f"branch{idx+1}")
        if bkey == "proband" or bkey in branches:
            bkey = f"{bkey}-{idx+1}"
        branches[bkey] = {
            "name": bname,
            "sub": bsub,
            "color": BRANCH_PALETTE[idx % len(BRANCH_PALETTE)],
        }
    if not branches:
        branches[sur_slug] = {"name": surname, "sub": proband_place or "Основная ветвь", "color": BRANCH_PALETTE[0]}

    cfg = {
        "archive_version": "2.1",
        "title": title,
        "subtitle": f"Семейный архив · {proband_year or ''}–2026".strip(" ·–"),
        "bio": f"Родословный архив семьи {surname}. Добавляйте карточки в people/ и пересобирайте сайт командой make build.",
        "proband": proband_id,
        "search_placeholder": f"{surname}, место, год, архив...",
        "privacy": {
            "living_cutoff_years": DEFAULT_LIVING_CUTOFF_YEARS,
            "public_hide_non_redistributable_scans": True,
        },
        "branches": branches,
        "groups": [
            {"section": None, "id": "all", "title": "Все персоны архива", "sub": "Полный архив: кровный род ({blood}) + свойственники и крёстные ({nonblood})"},
            {"section": "Фокус по роду", "id": "direct", "title": "Только прямые предки", "sub": "{direct} прямых предков"},
            {"section": "Фокус по роду", "id": "confirmed", "title": "Подтверждённые персоны", "sub": "Проверенные карточки"},
            {"section": "Фокус по роду", "id": "candidates", "title": "Кандидаты и гипотезы", "sub": "Архивные зацепки на проверку"},
        ],
        "letters": [],
    }
    (root / "archive.yaml").write_text(
        yaml.safe_dump(cfg, sort_keys=False, allow_unicode=True, width=110),
        encoding="utf-8",
    )

    person = {
        "id": proband_id,
        "name": {
            "full": proband_full,
            "short": f"{given} {surname}".strip(),
            "surname": surname,
            "given": given,
            **({"patronymic": patronymic} if patronymic else {}),
        },
        "sex": proband_sex,
        "living": "living",
        "privacy": "restricted",
        "bloodline": {
            "scope": "direct",
            "branch": "proband",
            "generation": 1,
            "relation": "пробанд",
        },
        "status": "confirmed",
        "birth": {
            **({"year": int(proband_year)} if proband_year else {}),
            **({"place": proband_place} if proband_place else {}),
        },
        "relations": {},
        "site": {"groups": ["all", "direct", "confirmed"]},
    }
    if not person["birth"]:
        person.pop("birth")

    pdir = people_dir / sur_slug / proband_id
    pdir.mkdir(parents=True, exist_ok=True)
    (pdir / "data.yaml").write_text(
        yaml.safe_dump(person, sort_keys=False, allow_unicode=True, width=110),
        encoding="utf-8",
    )

    if build_after and (root / "scripts" / "build.py").is_file():
        subprocess.run([sys.executable, str(root / "scripts" / "build.py")], cwd=root, check=True)

    return proband_id, pdir


def main():
    ap = argparse.ArgumentParser(description="Очистить демо-данные и настроить архив под свою семью.")
    ap.add_argument("--non-interactive", action="store_true", help="Не задавать вопросы, взять параметры из флагов")
    ap.add_argument("--title", help="Название архива")
    ap.add_argument("--name", help="ФИО пробанда (например: Иванов Иван Иванович)")
    ap.add_argument("--sex", choices=["M", "F", "U"], default="M")
    ap.add_argument("--year", type=int, help="Год рождения пробанда")
    ap.add_argument("--place", default="", help="Место рождения пробанда")
    ap.add_argument("--branches", help="Ветви через запятую (например: 'Ивановы, Петровы, Сидоровы, Смирновы')")
    ap.add_argument("--no-build", action="store_true")
    args = ap.parse_args()

    if args.non_interactive:
        if not args.name:
            sys.exit("Для --non-interactive укажите --name 'Фамилия Имя Отчество'")
        title = args.title or f"Древо семьи {args.name.split()[0]}"
        raw_branches = [b.strip() for b in (args.branches or args.name.split()[0]).split(",") if b.strip()]
        branches_spec = [{"name": b, "sub": "Родовая ветвь"} for b in raw_branches]
        proband_id, pdir = init_archive(
            BASE, title, args.name, args.sex, args.year, args.place, branches_spec, build_after=not args.no_build
        )
        print(f"Готово! Создан архив '{title}', карточка пробанда: {pdir / 'data.yaml'}")
        return

    print("=== Инициализация нового семейного архива ===")
    print("Внимание: текущие карточки в people/ и unclassified/ будут заменены чистой заготовкой.")
    confirm = input("Продолжить? [y/N]: ").strip().lower()
    if confirm not in ("y", "yes", "д", "да"):
        print("Отменено.")
        return

    proband_full = prompt("ФИО пробанда (центр древа, например: Иванов Иван Сергеевич)", "Иванов Иван Сергеевич")
    proband_sex = prompt("Пол (M / F)", "M").upper()
    if proband_sex not in ("M", "F", "U"):
        proband_sex = "U"
    yr_str = prompt("Год рождения пробанда", "1995")
    proband_year = int(yr_str) if yr_str.isdigit() else None
    proband_place = prompt("Место рождения (можно пропустить)", "")
    default_title = f"Древо семьи {proband_full.split()[0]}"
    title = prompt("Название архива", default_title)

    print("\nУкажите от 1 до 4 основных ветвей (например: фамилии бабушек и дедушек через запятую).")
    br_line = prompt("Ветви", f"{proband_full.split()[0]}")
    branches_spec = [{"name": b.strip(), "sub": "Родовая ветвь"} for b in br_line.split(",") if b.strip()]

    proband_id, pdir = init_archive(
        BASE, title, proband_full, proband_sex, proband_year, proband_place, branches_spec, build_after=not args.no_build
    )
    print(f"\nГотово! Пробанд: {proband_id}")
    print(f"Карточка создана: {pdir / 'data.yaml'}")
    print("Откройте site/index.html в браузере и добавляйте родителей и предков.")


if __name__ == "__main__":
    main()
