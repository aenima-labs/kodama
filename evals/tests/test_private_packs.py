from pathlib import Path

from circumstances.pack import lint_pack, load_pack


PACKS_ROOT = Path(__file__).resolve().parents[1] / "packs"


def test_private_kodama_packs_lint() -> None:
    packs = sorted(path for path in PACKS_ROOT.iterdir() if path.is_dir())
    assert packs, "expected private Kodama packs"
    for pack_dir in packs:
        pack = load_pack(pack_dir)
        warnings = lint_pack(pack)
        assert isinstance(warnings, list)
        assert pack.cases, pack.manifest.id
