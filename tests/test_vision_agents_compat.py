"""The vision-agents compatibility package (sdks/python): old names alias stream_agents modules.

Each check runs in a fresh interpreter. The aliases install a finder on sys.meta_path and the
deprecation warning fires once per process, so neither can be observed reliably, or left
behind, inside the pytest process.
"""

import subprocess
import sys
import textwrap


def _run(code: str) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        [sys.executable, "-c", textwrap.dedent(code)],
        capture_output=True,
        text=True,
        timeout=120,
    )


def _ok(code: str) -> str:
    result = _run(code)
    assert result.returncode == 0, result.stderr
    return result.stdout


def test_old_names_are_the_stream_agents_modules():
    _ok(
        """
        import vision_agents.core.llm.llm as old
        import stream_agents.core.llm.llm as new
        assert old is new
        import vision_agents.core, stream_agents.core
        assert vision_agents.core is stream_agents.core
        import vision_agents.cli.main, stream_agents.cli.main
        assert vision_agents.cli.main is stream_agents.cli.main
        import vision_agents.testing, stream_agents.testing
        assert vision_agents.testing is stream_agents.testing
        from vision_agents.plugins import getstream
        import stream_agents.getstream
        assert getstream is stream_agents.getstream
        from vision_agents.core import Agent
        from stream_agents.core import Agent as StreamAgent
        assert Agent is StreamAgent
        """
    )


def test_a_submodule_is_imported_once():
    _ok(
        """
        import sys
        import vision_agents.core.edge.types
        import stream_agents.core.edge.types as real
        assert real.__name__ == "stream_agents.core.edge.types"
        assert real.__spec__.name == "stream_agents.core.edge.types"
        copies = [
            name for name, module in list(sys.modules.items())
            if getattr(module, "__name__", "").startswith("vision_agents.core")
        ]
        assert copies == [], copies
        """
    )


def test_old_name_first_then_new_name():
    # Importing the new name after the old one must not load a second copy either.
    _ok(
        """
        from vision_agents.core.llm.llm import LLM as Old
        from stream_agents.core.llm.llm import LLM as New
        assert Old is New
        """
    )


def test_vision_agents_stays_a_namespace_package():
    # A regular vision_agents (or vision_agents.plugins) package would hide the directories
    # the frozen vision-agents-plugins-* install under them.
    _ok(
        """
        import vision_agents, vision_agents.plugins
        assert getattr(vision_agents, "__file__", None) is None
        assert getattr(vision_agents.plugins, "__file__", None) is None
        """
    )


def test_one_deprecation_warning():
    out = _ok(
        """
        import warnings
        with warnings.catch_warnings(record=True) as caught:
            warnings.simplefilter("always")
            import vision_agents.core.llm.llm
            import vision_agents.cli.main
            import vision_agents.testing
            from vision_agents.plugins import getstream
        ours = [w for w in caught if "vision_agents is now stream_agents" in str(w.message)]
        assert len(ours) == 1, [str(w.message) for w in ours]
        assert ours[0].category is DeprecationWarning
        print(ours[0].filename)
        """
    )
    # The warning points at the import line, not at the import machinery.
    assert out.strip() == "<string>"


def test_stream_agents_alone_does_not_warn():
    _ok(
        """
        import warnings
        with warnings.catch_warnings(record=True) as caught:
            warnings.simplefilter("always")
            from stream_agents.core import Agent
            from stream_agents import getstream
            import stream_agents
        assert not [w for w in caught if "vision_agents" in str(w.message)]
        """
    )


def test_unknown_old_name_is_not_found():
    result = _run("import vision_agents.core.no_such_module")
    assert result.returncode != 0
    assert "ModuleNotFoundError" in result.stderr
