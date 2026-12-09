"""Old vision_agents import paths, resolved to the stream_agents modules.

Vision Agents is now Stream Agents. ``vision_agents.core``, ``.cli``, ``.testing`` and
``.plugins.getstream`` are the modules of ``stream_agents.core``, ``.cli``, ``.testing`` and
``.getstream`` under their old names: the same module objects, not copies. The frozen
vision-agents-plugins-* packages subclass core's base classes, and an ``isinstance`` check
between the two names only holds if both names lead to one class.

``vision_agents`` stays a namespace package (no ``vision_agents/__init__.py``) and so does
``vision_agents.plugins``: the frozen plugins install their own ``vision_agents/plugins/<x>``
directories, which a regular package there would hide.

How a name resolves:

- The first old name imported runs its stub ``__init__.py`` here, which calls
  :func:`alias_package`. That installs :class:`_AliasFinder` at the front of
  ``sys.meta_path`` and puts the stream_agents package in ``sys.modules`` under the old name.
- Every later old name, ``vision_agents.core.llm.llm`` say, is claimed by the finder before
  the path finder could load ``stream_agents/core/llm/llm.py`` a second time as a new module.
  Its loader imports the stream_agents module and puts that in ``sys.modules`` under the old
  name, which is the object the import statement gets.
"""

import importlib
import importlib.abc
import importlib.machinery
import importlib.util
import sys
import warnings
from pathlib import Path
from types import CodeType, FrameType, ModuleType
from typing import Optional, Sequence

ALIASES = {
    "vision_agents.core": "stream_agents.core",
    "vision_agents.cli": "stream_agents.cli",
    "vision_agents.testing": "stream_agents.testing",
    "vision_agents.plugins.getstream": "stream_agents.getstream",
}

_HERE = str(Path(__file__).parent)
_warned = False


def target_of(fullname: str) -> Optional[str]:
    """The stream_agents name for an old name, or None when it is not one of the aliases."""
    for old, new in ALIASES.items():
        if fullname == old or fullname.startswith(old + "."):
            return new + fullname[len(old) :]
    return None


def _caller_stacklevel() -> int:
    """The stacklevel of the first frame outside the import machinery and ``vision_agents``.

    Pointing the warning at the line that imported the old name lets Python's default filter
    show it when that line is in ``__main__``. Frames in ``vision_agents/`` are skipped as well,
    which covers the frozen plugins installed there: ``from vision_agents.plugins import openai``
    is the line the warning names, not the plugin's own import of ``vision_agents.core``.
    ``warnings.warn`` itself skips importlib's bootstrap frames when it walks ``stacklevel``
    frames up, so only the others are counted.
    """
    frame: Optional[FrameType] = sys._getframe(2)  # the caller of _warn_once
    level = 2
    while frame is not None:
        filename = frame.f_code.co_filename
        if "importlib" in filename and "_bootstrap" in filename:
            frame = frame.f_back
            continue
        if not filename.startswith(_HERE):
            return level
        frame = frame.f_back
        level += 1
    return 2


def _warn_once(fullname: str) -> None:
    global _warned
    if _warned:
        return
    _warned = True
    warnings.warn(
        f"{fullname}: vision_agents is now stream_agents. Import stream_agents.core, "
        "stream_agents.cli, stream_agents.testing and stream_agents.getstream instead of "
        "vision_agents.core, .cli, .testing and .plugins.getstream, and depend on "
        "stream-agents instead of vision-agents.",
        DeprecationWarning,
        stacklevel=_caller_stacklevel(),
    )


class _AliasLoader(importlib.abc.Loader):
    def __init__(self, target: str) -> None:
        self._target = target

    def create_module(self, spec: importlib.machinery.ModuleSpec) -> None:
        # The default module is a placeholder: exec_module replaces it in sys.modules, and the
        # import system returns what sys.modules holds after exec_module. Returning the real
        # module here instead would overwrite its __spec__ with the alias's.
        return None

    def exec_module(self, module: ModuleType) -> None:
        fullname = module.__name__
        _warn_once(fullname)
        sys.modules[fullname] = importlib.import_module(self._target)

    def get_code(self, fullname: str) -> Optional[CodeType]:
        # For `python -m vision_agents.cli`: runpy runs the target's code as __main__.
        spec = importlib.util.find_spec(self._target)
        if spec is None or spec.loader is None:
            return None
        get_code = getattr(spec.loader, "get_code", None)
        return get_code(self._target) if get_code is not None else None


class _AliasFinder(importlib.abc.MetaPathFinder):
    def find_spec(
        self,
        fullname: str,
        path: Optional[Sequence[str]],
        target: Optional[ModuleType] = None,
    ) -> Optional[importlib.machinery.ModuleSpec]:
        real = target_of(fullname)
        if real is None:
            return None
        real_spec = importlib.util.find_spec(real)
        if real_spec is None:
            return None
        spec = importlib.machinery.ModuleSpec(
            fullname,
            _AliasLoader(real),
            is_package=real_spec.submodule_search_locations is not None,
        )
        if real_spec.submodule_search_locations is not None:
            spec.submodule_search_locations = list(real_spec.submodule_search_locations)
        return spec


def _install_finder() -> None:
    if not any(isinstance(f, _AliasFinder) for f in sys.meta_path):
        sys.meta_path.insert(0, _AliasFinder())


def alias_package(fullname: str) -> None:
    """Called by a stub ``__init__.py``: make ``fullname`` the stream_agents package."""
    _install_finder()
    real = target_of(fullname)
    assert real is not None, fullname
    _warn_once(fullname)
    # The import system returns sys.modules[fullname] once the stub has run, so the stub
    # module itself is dropped and the old name is bound to the stream_agents package.
    sys.modules[fullname] = importlib.import_module(real)
