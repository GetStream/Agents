import logging

import pytest
from stream_agents.core.utils.logging import MAIN_LOGGER, configure_sdk_logger


@pytest.fixture
def fresh_loggers():
    """Give each test unconfigured SDK loggers, and put the originals back after."""
    names = ("stream_agents", "vision_agents")
    saved = {}
    for name in names:
        log = logging.getLogger(name)
        saved[name] = (list(log.handlers), log.level, log.propagate)
        log.handlers = []
        log.setLevel(logging.NOTSET)
        log.propagate = True
    yield [logging.getLogger(name) for name in names]
    for name, (handlers, level, propagate) in saved.items():
        log = logging.getLogger(name)
        log.handlers = handlers
        log.setLevel(level)
        log.propagate = propagate


class TestConfigureSdkLogger:
    def test_configures_stream_agents_and_vision_agents(self, fresh_loggers):
        configure_sdk_logger(logging.DEBUG)

        for log in fresh_loggers:
            assert len(log.handlers) == 1, log.name
            assert log.level == logging.DEBUG, log.name
            assert log.propagate is False, log.name

    def test_stream_agents_module_loggers_inherit_the_handler(self, fresh_loggers):
        configure_sdk_logger(logging.INFO)

        child = logging.getLogger("stream_agents.dispatch")
        assert child.hasHandlers()
        assert child.getEffectiveLevel() == logging.INFO

    def test_legacy_plugin_loggers_inherit_the_handler(self, fresh_loggers):
        # The vision-agents-plugins-* packages, frozen at 0.6.9, log under vision_agents.plugins.
        configure_sdk_logger(logging.INFO)

        child = logging.getLogger("vision_agents.plugins.openai.openai_llm")
        assert child.hasHandlers()
        assert child.getEffectiveLevel() == logging.INFO

    def test_main_logger_is_stream_agents(self):
        assert MAIN_LOGGER is logging.getLogger("stream_agents")

    def test_keeps_an_app_configured_logger(self, fresh_loggers):
        stream_agents = fresh_loggers[0]
        own = logging.NullHandler()
        stream_agents.addHandler(own)
        stream_agents.setLevel(logging.WARNING)

        configure_sdk_logger(logging.DEBUG)

        assert stream_agents.handlers == [own]
        assert stream_agents.level == logging.WARNING
