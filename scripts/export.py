#!/usr/bin/env python3
"""Build a standalone, linearly independent family handoff archive from Git HEAD."""
from concurrent.futures import ThreadPoolExecutor
import hashlib
import io
import math
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
from zipfile import ZipFile, ZIP_DEFLATED, ZIP_STORED

import yaml
from PIL import Image, ImageStat
from validate import BASE, sha256_file

ROOT = Path(BASE)
LIMIT = 50_000_000
OUTPUT = ROOT / "family-archive.zip"

IMAGE_EXTS = {".jpg", ".jpeg", ".png"}
STORED_EXTS = {".jpg", ".jpeg", ".png", ".webp", ".gif"}
YAML_LOADER = getattr(yaml, "CSafeLoader", yaml.SafeLoader)
YAML_DUMPER = getattr(yaml, "CSafeDumper", yaml.SafeDumper)
EXCLUDED_PATHS = (
    "context",
    "site",
    ".githooks",
    ".gitignore",
    "AGENT.md",
    "AGENTS.md",
    "CLAUDE.md",
    ".agents",
    "docs",
    "tests",
    "scripts/export.py",
)

# Single-pass export profiles (always encoded directly from untouched staged originals).
# Priority classes:
#   1: Confirmed direct/blood-sibling records + all personal portraits/certificates (highest fidelity)
#   2: Candidates, in-laws, godparents + key unclassified docs (gallery or referenced from people/)
#   3: Auxiliary unclassified context (neighbors, parallel branches, non-referenced clippings)
# Each tier: (name, {class: (jpeg_quality, max_megapixels)}, sepia_to_gray_classes)
EXPORT_PROFILES = (
    ("high",     {1: (84, 3.6), 2: (80, 2.6), 3: (74, 2.0)}, (2, 3)),
    ("balanced", {1: (82, 3.0), 2: (76, 2.2), 3: (70, 1.6)}, (1, 2, 3)),
    ("compact",  {1: (78, 2.6), 2: (72, 1.8), 3: (66, 1.4)}, (1, 2, 3)),
    ("tight",    {1: (74, 2.2), 2: (68, 1.5), 3: (60, 1.1)}, (1, 2, 3)),
    ("ultra",    {1: (68, 1.8), 2: (62, 1.3), 3: (54, 0.9)}, (1, 2, 3)),
)

SHEET_RE = re.compile(r"(f_?r?\d+).*?(d\d+[а-яa-z]?).*?(l\d+[a-z]*|k\d+|a\d+)", re.IGNORECASE)
NEGATIVE_TITLE_TOKENS = ("отрицательн", "исключён", "исключен")


def stage(dest):
    """Snapshot Git HEAD directly into dest, excluding local/dev-only paths."""
    if not (ROOT / ".git").exists():
        raise ValueError("Для экспорта нужен Git-репозиторий Family с коммитом HEAD.")
    commit = subprocess.check_output(["git", "rev-parse", "--verify", "HEAD"], cwd=ROOT, text=True).strip()
    dest.mkdir(parents=True, exist_ok=True)
    cmd = ["git", "archive", "--format=tar", commit, "--", ".", *(f":(exclude){p}" for p in EXCLUDED_PATHS)]
    proc = subprocess.Popen(cmd, cwd=ROOT, stdout=subprocess.PIPE)
    raw_bytes = 0
    try:
        with tarfile.open(fileobj=proc.stdout, mode="r|*") as tar:
            for member in tar:
                if member.issym() or member.islnk():
                    raise ValueError(f"Символическая ссылка в коммите: {member.name}")
                target = (dest / member.name).resolve()
                if dest.resolve() not in (target, *target.parents):
                    raise ValueError(f"Небезопасный путь в архиве: {member.name}")
                if member.isdir():
                    target.mkdir(parents=True, exist_ok=True)
                elif member.isfile():
                    target.parent.mkdir(parents=True, exist_ok=True)
                    src_f = tar.extractfile(member)
                    if src_f is not None:
                        with src_f, open(target, "wb") as dst_f:
                            shutil.copyfileobj(src_f, dst_f)
                        raw_bytes += member.size
                        if member.mode & 0o111:
                            target.chmod(0o755)
    finally:
        if proc.stdout:
            proc.stdout.close()
        rc = proc.wait()
        if rc != 0:
            raise subprocess.CalledProcessError(rc, cmd)
    print(f"Git {commit[:12]} — {raw_bytes:,} байт сырых данных в выборке", flush=True)
    return commit


def iter_yaml_files(folder):
    paths = sorted(folder.rglob("data.yaml"))
    uncl = folder / "unclassified/index.yaml"
    if uncl.exists():
        paths.append(uncl)
    return paths


def load_yaml(path):
    return yaml.load(path.read_text(encoding="utf-8"), Loader=YAML_LOADER)


def dump_yaml(path, data):
    path.write_text(
        yaml.dump(data, Dumper=YAML_DUMPER, sort_keys=False, allow_unicode=True, width=110),
        encoding="utf-8",
    )


def collect_portraits(folder):
    """Return absolute paths of all portrait files (never pruned)."""
    portraits = set()
    for path in folder.rglob("data.yaml"):
        data = load_yaml(path)
        if isinstance(data, dict) and data.get("portrait"):
            portraits.add((path.parent / data["portrait"]).resolve())
    return portraits


def deduplicate_exact_files(folder):
    """If two owned docs have identical SHA-256, convert the duplicate into a cross-reference."""
    by_hash = {}
    rewrites = {}  # dup_abs -> canonical_abs
    saved_bytes = 0
    for path in sorted(folder.rglob("data.yaml")):
        data = load_yaml(path)
        if not isinstance(data, dict):
            continue
        for doc in data.get("docs") or []:
            if not isinstance(doc, dict) or not doc.get("file"):
                continue
            fp = (path.parent / doc["file"]).resolve()
            if not fp.is_file():
                continue
            digest = sha256_file(fp)
            if digest in by_hash and by_hash[digest] != fp:
                rewrites[fp] = by_hash[digest]
            else:
                by_hash[digest] = fp

    if not rewrites:
        return 0, 0

    for dup_abs, canon_abs in rewrites.items():
        if dup_abs.exists():
            saved_bytes += dup_abs.stat().st_size
            dup_abs.unlink()

    for path in iter_yaml_files(folder):
        data = load_yaml(path)
        changed = False
        items = [data, *(data.get("docs") or [])] if isinstance(data, dict) else (data or [])
        for item in items:
            if not isinstance(item, dict):
                continue
            for key in ("portrait", "file", "ref", "url"):
                value = item.get(key)
                if not value or str(value).startswith(("http://", "https://")):
                    continue
                resolved = (path.parent / value).resolve()
                if resolved in rewrites:
                    rel_canon = os.path.relpath(rewrites[resolved], path.parent).replace("\\", "/")
                    if key == "file":
                        item.pop("file", None)
                        item.pop("sha256", None)
                        item["ref"] = rel_canon
                    else:
                        item[key] = rel_canon
                    changed = True
        if changed:
            dump_yaml(path, data)
    return len(rewrites), saved_bytes


def prune_redundant(folder):
    """Remove strictly linearly dependent images from the export copy while preserving all metadata."""
    portraits = collect_portraits(folder)
    omitted = {}  # resolved_path -> reason
    counts = {"dups": 0, "collages": 0, "fulls": 0, "negatives": 0}

    dup_cnt, saved_bytes = deduplicate_exact_files(folder)
    counts["dups"] = dup_cnt

    # Gather all image files in people/ and unclassified/
    all_images = [
        p.resolve() for p in sorted(folder.rglob("*"))
        if p.is_file() and p.suffix.lower() in IMAGE_EXTS
        and (folder / "people" in p.parents or folder / "unclassified" in p.parents)
    ]

    # 1. Derived comparison collages (stitched from primary scans already in archive)
    for img in all_images:
        if img in portraits:
            continue
        if "comparison" in img.name.lower():
            omitted[img] = "коллаж исключён из ZIP (первоисточники в архиве)"
            counts["collages"] += 1

    # 2. Redundant full spreads paired with a native-resolution crop of the same archival sheet
    by_sheet = {}
    for img in all_images:
        if img in omitted:
            continue
        m = SHEET_RE.search(img.name)
        if m:
            key = tuple(part.lower() for part in m.groups())
            by_sheet.setdefault(key, []).append(img)

    for items in by_sheet.values():
        fulls = [p for p in items if "_full." in p.name.lower() and p not in portraits]
        crops = [p for p in items if "_full." not in p.name.lower()]
        if not fulls or not crops:
            continue
        crop_dims = []
        for c in crops:
            with Image.open(c) as imc:
                crop_dims.append(imc.size)
        for f in fulls:
            with Image.open(f) as imf:
                fw, fh = imf.size
            if any((fw * fh) > 3.0 * (cw * ch) and cw >= 0.65 * fw for cw, ch in crop_dims):
                omitted[f] = "полный разворот исключён из ZIP (целевая строка сохранена без потери разрешения)"
                counts["fulls"] += 1

    # 3. Negative-check / excluded-namesake scans in unclassified/index.yaml
    uncl_path = folder / "unclassified/index.yaml"
    if uncl_path.exists():
        uncl_data = load_yaml(uncl_path) or {}
        for doc in uncl_data.get("docs") or []:
            fn = doc.get("file") or ""
            if not fn:
                continue
            fp = (uncl_path.parent / fn).resolve()
            if not fp.is_file() or fp.suffix.lower() not in IMAGE_EXTS or fp in portraits or fp in omitted:
                continue
            title_low = (doc.get("title") or "").lower()
            if "negative" in fn.lower() or any(tok in title_low for tok in NEGATIVE_TITLE_TOKENS):
                omitted[fp] = "скан отрицательной проверки исключён из ZIP (запись и шифр сохранены)"
                counts["negatives"] += 1

    if not omitted:
        return counts, saved_bytes

    root_res = folder.resolve()
    omitted_meta = {}
    for fp, reason in omitted.items():
        if fp.exists():
            saved_bytes += fp.stat().st_size
            fp.unlink()
        rel = fp.relative_to(root_res).as_posix()
        omitted_meta[fp] = {"file": rel, "reason": reason}

    # Rewrite YAML entries to keep full text/citations/URLs while removing broken file/ref pointers
    for path in iter_yaml_files(folder):
        data = load_yaml(path)
        changed = False
        docs = data.get("docs") if isinstance(data, dict) else None
        if not isinstance(docs, list):
            continue
        for item in docs:
            if not isinstance(item, dict):
                continue
            for key in ("file", "ref", "url"):
                value = item.get(key)
                if not value or str(value).startswith(("http://", "https://")):
                    continue
                resolved = (path.parent / value).resolve()
                if resolved in omitted_meta:
                    item.pop(key, None)
                    if key == "file":
                        item.pop("sha256", None)
                        if "gallery" in item:
                            item["gallery"] = False
                    item["export_omitted"] = dict(omitted_meta[resolved])
                    changed = True
        if changed:
            dump_yaml(path, data)

    return counts, saved_bytes


def classify_images(folder):
    """Assign priority class (1=core, 2=extended/key, 3=auxiliary) and image role to every staged image."""
    refs_to_uncl = set()
    meta = {}  # rel_posix -> (priority_class, is_archival, is_personal)
    root_res = folder.resolve()

    for path in sorted(folder.rglob("data.yaml")):
        data = load_yaml(path)
        if not isinstance(data, dict):
            continue
        status = data.get("status")
        scope = (data.get("bloodline") or {}).get("scope")
        port = data.get("portrait")
        if port:
            p_abs = (path.parent / port).resolve()
            if p_abs.is_file() and p_abs.suffix.lower() in IMAGE_EXTS:
                rel = p_abs.relative_to(root_res).as_posix()
                pfn = p_abs.name.lower()
                if pfn.startswith("arch_"):
                    cls = 1 if (status == "confirmed" and scope in ("direct", "blood_sibling")) else 2
                    prev = meta.get(rel)
                    if prev is None or cls < prev[0]:
                        meta[rel] = (cls, True, False)
                else:
                    meta[rel] = (1, False, True)
        for doc in data.get("docs") or []:
            if not isinstance(doc, dict):
                continue
            if doc.get("ref"):
                r_abs = (path.parent / doc["ref"]).resolve()
                if r_abs.is_file():
                    r_rel = r_abs.relative_to(root_res).as_posix()
                    if r_rel.startswith("unclassified/"):
                        refs_to_uncl.add(r_rel)
            if doc.get("file"):
                f_abs = (path.parent / doc["file"]).resolve()
                if not f_abs.is_file() or f_abs.suffix.lower() not in IMAGE_EXTS:
                    continue
                rel = f_abs.relative_to(root_res).as_posix()
                fn = f_abs.name.lower()
                is_personal = fn.startswith(("doc_", "portrait_", "photo_")) or doc.get("type") == "portrait"
                cls = 1 if ((status == "confirmed" and scope in ("direct", "blood_sibling")) or is_personal) else 2
                prev = meta.get(rel)
                if prev is None or cls < prev[0]:
                    meta[rel] = (cls, fn.startswith("arch_"), is_personal)

    uncl_path = folder / "unclassified/index.yaml"
    if uncl_path.exists():
        uncl_data = load_yaml(uncl_path) or {}
        for doc in uncl_data.get("docs") or []:
            fn = doc.get("file") or ""
            if not fn:
                continue
            f_abs = (uncl_path.parent / fn).resolve()
            if not f_abs.is_file() or f_abs.suffix.lower() not in IMAGE_EXTS:
                continue
            rel = f_abs.relative_to(root_res).as_posix()
            if rel in meta:
                continue
            cls = 2 if (doc.get("gallery") or rel in refs_to_uncl) else 3
            meta[rel] = (cls, fn.lower().startswith("arch_"), False)

    # Catch any remaining images (e.g. minimal unit-test repos)
    for p in sorted(folder.rglob("*")):
        if p.is_file() and p.suffix.lower() in IMAGE_EXTS:
            rel = p.resolve().relative_to(root_res).as_posix()
            meta.setdefault(rel, (1, False, False))

    return meta


def encode_one(orig_path, rel_posix, quality, max_mp, allow_mono_gray, allow_sepia_gray):
    """Encode a single image from its untouched original in memory using megapixel cap and smart grayscale."""
    orig_bytes = orig_path.read_bytes()
    orig_size = len(orig_bytes)
    orig_is_jpg = orig_path.suffix.lower() in (".jpg", ".jpeg")

    with Image.open(io.BytesIO(orig_bytes)) as im:
        w, h = im.size
        mp = (w * h) / 1_000_000.0
        if im.mode in ("RGBA", "LA", "P"):
            bg = Image.new("RGB", im.size, (255, 255, 255))
            if im.mode == "P":
                im = im.convert("RGBA")
            bg.paste(im, mask=im.split()[-1] if im.mode in ("RGBA", "LA") else None)
            work = bg
        elif im.mode == "L":
            work = im.copy()
        else:
            work = im.convert("RGB")

        resized = False
        if max_mp and mp > max_mp:
            scale = math.sqrt(max_mp / mp)
            nw = max(1, int(round(w * scale)))
            nh = max(1, int(round(h * scale)))
            work = work.resize((nw, nh), Image.Resampling.LANCZOS)
            resized = True

        converted_gray = False
        if work.mode == "RGB" and (allow_mono_gray or allow_sepia_gray):
            small = work.convert("YCbCr").resize((64, 64), Image.Resampling.BILINEAR)
            _, cb, cr = small.split()
            st_cb = ImageStat.Stat(cb)
            st_cr = ImageStat.Stat(cr)
            tint = max(abs(st_cb.mean[0] - 128.0), abs(st_cr.mean[0] - 128.0))
            variety = max(st_cb.stddev[0], st_cr.stddev[0])
            if (allow_mono_gray and tint < 6.0 and variety < 5.0) or (allow_sepia_gray and variety < 7.0):
                work = work.convert("L")
                converted_gray = True

        buf = io.BytesIO()
        work.save(buf, "JPEG", quality=quality, optimize=True, progressive=True, subsampling=2)
        new_bytes = buf.getvalue()

    # Never bloat: if original JPEG is already smaller (even if resized!),
    # keeping the original gives BOTH higher resolution AND smaller file size.
    keep_original = False
    if orig_is_jpg and len(new_bytes) >= orig_size:
        keep_original = True
    elif not resized and len(new_bytes) >= orig_size:
        keep_original = True
    elif orig_is_jpg and not resized and not converted_gray:
        saved = orig_size - len(new_bytes)
        if saved < max(4096, int(orig_size * 0.02)):
            keep_original = True

    dst_rel = Path(rel_posix) if keep_original else Path(rel_posix).with_suffix(".jpg")
    out_bytes = orig_bytes if keep_original else new_bytes
    digest = hashlib.sha256(out_bytes).hexdigest()
    return (
        rel_posix,
        dst_rel.as_posix(),
        digest,
        out_bytes,
        resized and not keep_original,
        work.mode == "L" and not keep_original,
    )


def apply_profile(orig_folder, work_folder, image_meta, profile, skip_if_over=None):
    """Encode images in memory; materialize work_folder and rewrite YAMLs only if under skip_if_over."""
    _, class_cfg, sepia_gray_classes = profile
    if not image_meta:
        if work_folder.exists():
            shutil.rmtree(work_folder)
        shutil.copytree(orig_folder, work_folder)
        return {"images": 0, "resized": 0, "gray": 0, "bytes": 0, "materialized": True}

    tasks = []
    for rel_posix, (cls, is_arch, is_personal) in image_meta.items():
        q, max_mp = class_cfg[cls]
        allow_mono_gray = not is_personal
        allow_sepia_gray = is_arch and cls in sepia_gray_classes
        tasks.append((orig_folder / rel_posix, rel_posix, q, max_mp, allow_mono_gray, allow_sepia_gray))

    max_workers = min(8, os.cpu_count() or 4)
    encoded = []
    stats = {"images": len(tasks), "resized": 0, "gray": 0, "bytes": 0, "materialized": False}
    with ThreadPoolExecutor(max_workers=max_workers) as pool:
        for res in pool.map(lambda a: encode_one(*a), tasks):
            encoded.append(res)
            stats["bytes"] += len(res[3])
            if res[4]:
                stats["resized"] += 1
            if res[5]:
                stats["gray"] += 1

    if skip_if_over is not None and stats["bytes"] >= skip_if_over:
        return stats

    if work_folder.exists():
        shutil.rmtree(work_folder)

    # Copy only non-image files (skip copying originals that are being freshly written below)
    orig_res = orig_folder.resolve()
    skip_abs = {(orig_res / rel).resolve() for rel in image_meta}

    def ignore_staged_images(cur_dir, names):
        base = Path(cur_dir).resolve()
        return [n for n in names if (base / n) in skip_abs]

    shutil.copytree(orig_folder, work_folder, ignore=ignore_staged_images)

    replacements = {}  # orig_work_abs -> (dst_work_abs, sha256)
    for orig_rel, dst_rel, digest, out_bytes, _, _ in encoded:
        dst_path = work_folder / dst_rel
        dst_path.parent.mkdir(parents=True, exist_ok=True)
        dst_path.write_bytes(out_bytes)
        src_abs = (work_folder / orig_rel).resolve()
        dst_abs = dst_path.resolve()
        replacements[src_abs] = (dst_abs, digest)

    # Update YAML paths and SHA-256 hashes (including cross-person refs and shared portraits)
    for path in iter_yaml_files(work_folder):
        data = load_yaml(path)
        changed = False
        items = [data, *(data.get("docs") or [])] if isinstance(data, dict) else (data or [])
        for item in items:
            if not isinstance(item, dict):
                continue
            for key in ("portrait", "file", "ref", "url"):
                value = item.get(key)
                if not value or str(value).startswith(("http://", "https://")):
                    continue
                src = (path.parent / value).resolve()
                if src in replacements:
                    dst_path, new_hash = replacements[src]
                    if dst_path != src:
                        item[key] = str(Path(value).with_suffix(dst_path.suffix))
                        changed = True
                    if key == "file" and item.get("sha256") != new_hash:
                        item["sha256"] = new_hash
                        changed = True
        if changed:
            dump_yaml(path, data)

    stats["materialized"] = True
    return stats


def run_quiet(cmd, cwd):
    res = subprocess.run(cmd, cwd=cwd, capture_output=True, text=True)
    if res.returncode != 0:
        detail = (res.stdout + "\n" + res.stderr).strip()
        raise ValueError(f"Ошибка {' '.join(cmd)}:\n{detail}")


def pack(folder, output, commit):
    if (folder / "scripts/build.py").is_file() and (folder / "people").is_dir():
        run_quiet([sys.executable, "-B", "scripts/build.py", "--gedcom-only"], cwd=folder)
    if (folder / "scripts/validate.py").is_file():
        run_quiet([sys.executable, "-B", "scripts/validate.py"], cwd=folder)
    with ZipFile(output, "w", ZIP_DEFLATED, compresslevel=9) as archive:
        archive.comment = commit.encode("ascii")
        for path in sorted(folder.rglob("*")):
            if path.is_file():
                ct = ZIP_STORED if path.suffix.lower() in STORED_EXTS else ZIP_DEFLATED
                archive.write(path, path.relative_to(folder.parent), compress_type=ct)
    return output.stat().st_size


def export():
    OUTPUT.parent.mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory() as tmp:
        tmp_path = Path(tmp)
        orig_folder = tmp_path / "orig"
        work_folder = tmp_path / "family-archive"
        target = tmp_path / OUTPUT.name

        commit = stage(orig_folder)
        if (orig_folder / "scripts/validate.py").is_file():
            run_quiet([sys.executable, "-B", "scripts/validate.py"], cwd=orig_folder)

        prune_counts, pruned_bytes = prune_redundant(orig_folder)
        total_pruned = sum(prune_counts.values())
        if total_pruned:
            parts = [f"{k}={v}" for k, v in prune_counts.items() if v]
            print(f"Очистка дублей ({', '.join(parts)}): −{pruned_bytes:,} байт сырых данных", flush=True)

        image_meta = classify_images(orig_folder)
        size = None
        chosen_profile = "raw"
        chosen_stats = None

        if not image_meta:
            shutil.copytree(orig_folder, work_folder)
            size = pack(work_folder, target, commit)
        else:
            for idx, profile in enumerate(EXPORT_PROFILES):
                is_last = idx == len(EXPORT_PROFILES) - 1
                stats = apply_profile(
                    orig_folder,
                    work_folder,
                    image_meta,
                    profile,
                    skip_if_over=None if is_last else LIMIT,
                )
                chosen_profile = profile[0]
                chosen_stats = stats
                if not stats["materialized"]:
                    print(
                        f"Профиль '{chosen_profile}': пропуск упаковки — одни фото {stats['bytes']:,} байт >= {LIMIT:,} "
                        f"(фото={stats['images']}, resize={stats['resized']}, gray={stats['gray']})",
                        flush=True,
                    )
                    size = stats["bytes"]
                    continue
                size = pack(work_folder, target, commit)
                print(
                    f"Профиль '{chosen_profile}': {size:,} байт "
                    f"(фото={stats['images']}, resize={stats['resized']}, gray={stats['gray']})",
                    flush=True,
                )
                if size < LIMIT:
                    break

        if size >= LIMIT:
            raise ValueError(f"ZIP весит {size} байт при лимите < {LIMIT}. Предыдущий ZIP сохранён.")

        with ZipFile(target) as archive:
            broken = archive.testzip()
            if broken:
                raise ValueError(f"Ошибка CRC: {broken}")
            count = len(archive.namelist())

        # Atomic move onto OUTPUT's filesystem without creating visible folders in repo root
        staged_out = OUTPUT.parent / f".{OUTPUT.name}.{os.getpid()}.tmp"
        try:
            shutil.copyfile(target, staged_out)
            staged_out.chmod(0o600)
            staged_out.replace(OUTPUT)
        finally:
            if staged_out.exists():
                staged_out.unlink()

    headroom = LIMIT - size
    extra = f", профиль {chosen_profile}" if chosen_stats else ""
    print(f"{OUTPUT} — {size:,} байт (запас {headroom / 1_000_000:.2f} МБ), {count} файлов{extra}, CRC OK")


if __name__ == "__main__":
    try:
        export()
    except (ValueError, OSError, subprocess.CalledProcessError) as exc:
        sys.exit(f"Ошибка экспорта: {exc}")
