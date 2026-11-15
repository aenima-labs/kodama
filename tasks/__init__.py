"""Root invoke namespace — aenima monorepo task runner.

Run from the repo root:
    uv run inv --list
    uv run inv dev.up
    uv run inv deploy.bootstrap       # one-time GCP bootstrap
    uv run inv deploy.plan / apply    # terraform plan / apply
    uv run inv deploy.build           # build + push Docker image
    uv run inv deploy.run --env=dev   # deploy to Cloud Run
    uv run inv test.unit              # fast unit tests (CI gate)
    uv run inv test.integration       # integration tests (needs dev.up)
    uv run inv test.e2e               # end-to-end harness (needs dev.up)
    uv run inv test.all               # full suite
    uv run inv backend.test           # alias: Go tests only (use test.go instead)
    uv run inv listener.run --device=macos   # listener app
    uv run inv donor.run    --device=macos   # donor app
    uv run inv brand.marks                   # regenerate icons and bump both build numbers
    uv run inv brand-tree.explore            # trace the bonsai illustration + comparison sheet
    uv run inv memorome.bootstrap --donor=donor-elias
uv run inv memorome.bootstrap --donor=donor-elias --url=https://dev.api.kodama.house
    uv run inv memorome.maintain --session=<uuid>
    uv run inv llm.pull --model=gemma4:e4b
    uv run inv llm.bench
    uv run inv onboarding.validate           # validate the donor onboarding graph
    uv run inv onboarding.graph              # render it as a mermaid diagram
    uv run inv research.fetch                # download open-access PDFs from research/papers.yaml
    uv run inv research.bib                  # regenerate research/bibliography.bib
    uv run inv worktree.add --name=hotfix    # new sibling worktree, bootstrapped
    uv run inv worktree.list                 # list worktrees + dev-stack owner
    uv run inv docs.architecture             # render docs/img/kodama-components.{svg,png}
    uv run inv explainer.build               # how-it-works deck: pdf, html, video, pptx
    uv run inv platform.run                  # platform (Next on :3000)
    uv run inv kdctl.install                 # put the operator CLI on the Homebrew bin path
"""

from invoke import Collection

from tasks import backend as backend_mod
from tasks import brand as brand_mod
from tasks import brand_tree as brand_tree_mod
from tasks import corpus as corpus_mod
from tasks import demo as demo_mod
from tasks import deploy as deploy_mod
from tasks import dev as dev_mod
from tasks import docs as docs_mod
from tasks import donor as donor_mod
from tasks import explainer as explainer_mod
from tasks import infra as infra_mod
from tasks import ios as ios_mod
from tasks import kdctl as kdctl_mod
from tasks import listener as listener_mod
from tasks import llm as llm_mod
from tasks import memorome as memorome_mod
from tasks import onboarding as onboarding_mod
from tasks import platform_desk as platform_mod
from tasks import queue as queue_mod
from tasks import research as research_mod
from tasks import test as test_mod
from tasks import worktree as worktree_mod

ns = Collection()
ns.add_collection(Collection.from_module(dev_mod), name="dev")
# The module is not called platform.py: invoke puts tasks/ on sys.path, where a
# file with that name would hide the stdlib `platform` module from any library
# that imports it later. The collection (inv platform.*) is still `platform`.
ns.add_collection(Collection.from_module(platform_mod), name="platform")
ns.add_collection(Collection.from_module(docs_mod), name="docs")
ns.add_collection(Collection.from_module(backend_mod), name="backend")
ns.add_collection(Collection.from_module(brand_mod), name="brand")
ns.add_collection(Collection.from_module(brand_tree_mod), name="brand-tree")
ns.add_collection(Collection.from_module(listener_mod), name="listener")
ns.add_collection(Collection.from_module(donor_mod), name="donor")
ns.add_collection(Collection.from_module(explainer_mod), name="explainer")
ns.add_collection(Collection.from_module(infra_mod), name="infra")
ns.add_collection(Collection.from_module(ios_mod), name="ios")
ns.add_collection(Collection.from_module(corpus_mod), name="corpus")
ns.add_collection(Collection.from_module(llm_mod), name="llm")
ns.add_collection(Collection.from_module(memorome_mod), name="memorome")
ns.add_collection(Collection.from_module(onboarding_mod), name="onboarding")
ns.add_collection(Collection.from_module(queue_mod), name="queue")
ns.add_collection(Collection.from_module(research_mod), name="research")
ns.add_collection(Collection.from_module(test_mod), name="test")
ns.add_collection(Collection.from_module(deploy_mod), name="deploy")
ns.add_collection(Collection.from_module(demo_mod), name="demo")
ns.add_collection(Collection.from_module(worktree_mod), name="worktree")
ns.add_collection(Collection.from_module(kdctl_mod), name="kdctl")
