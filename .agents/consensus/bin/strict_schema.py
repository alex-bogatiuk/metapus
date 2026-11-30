#!/usr/bin/env python3
"""Строгая копия JSON-схемы для `codex exec --output-schema`.

  strict_schema.py <schema>   → stdout

Structured outputs OpenAI требуют, чтобы каждое свойство объекта было в
`required`, а `additionalProperties` был false. Необязательное свойство схемы
становится обязательным, но допускающим null; null в ответе bin/astra потом
выбрасывает. Исходные схемы (их же читает agy у Neon) не меняются.
"""
import json
import sys


def strict(node):
    if isinstance(node, list):
        for n in node:
            strict(n)
        return
    if not isinstance(node, dict):
        return
    props = node.get("properties")
    if isinstance(props, dict):
        required = set(node.get("required", []))
        for key, prop in props.items():
            strict(prop)
            if key in required:
                continue
            t = prop.get("type")
            if isinstance(t, str):
                prop["type"] = [t, "null"]
            elif isinstance(t, list) and "null" not in t:
                prop["type"] = t + ["null"]
            if "enum" in prop and None not in prop["enum"]:
                prop["enum"] = prop["enum"] + [None]
        node["required"] = list(props)
        node["additionalProperties"] = False
    for key in ("items", "anyOf", "oneOf", "allOf", "$defs", "definitions"):
        sub = node.get(key)
        if isinstance(sub, dict) and key in ("$defs", "definitions"):
            for v in sub.values():
                strict(v)
        elif sub is not None:
            strict(sub)


schema = json.load(open(sys.argv[1]))
strict(schema)
json.dump(schema, sys.stdout, ensure_ascii=False, indent=2)
print()
