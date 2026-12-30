import json
import logging
import sys

from spo.logging import JsonFormatter, module_of


def test_module_of_uses_feature_for_our_code_and_parent_for_others():
    assert module_of("spo.health") == "health"
    assert module_of("spo.planning.service") == "planning"
    assert module_of("uvicorn.error") == "uvicorn"
    assert module_of("asyncpg.pool.connection") == "pool"
    assert module_of("root") == "root"


def test_formatter_writes_one_json_line_with_required_keys():
    record = logging.LogRecord("spo.health", logging.WARNING, __file__, 1, "줄\n바꿈 %s", ("값",), None)
    line = JsonFormatter().format(record)
    assert "\n" not in line
    body = json.loads(line)
    assert body["level"] == "WARN"
    assert body["service"] == "expo-spo-server"
    assert body["module"] == "health"
    assert body["message"] == "줄\n바꿈 값"
    assert body["@timestamp"].endswith("+00:00")


def test_critical_is_written_as_error():
    record = logging.LogRecord("spo.health", logging.CRITICAL, __file__, 1, "x", (), None)
    assert json.loads(JsonFormatter().format(record))["level"] == "ERROR"


def test_stack_trace_starts_with_exception_name():
    try:
        raise ValueError("잘못된 값")
    except ValueError:
        record = logging.LogRecord("spo.health", logging.ERROR, __file__, 1, "x", (), sys.exc_info())
    stack = json.loads(JsonFormatter().format(record))["stack_trace"]
    assert stack.startswith("ValueError: 잘못된 값\nTraceback (most recent call last):")
