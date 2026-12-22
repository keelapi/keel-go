from __future__ import annotations

import unittest

from backport_schemas import backport


def spec(**schemas: object) -> dict:
    return {"openapi": "3.1.0", "paths": {"/a": {}}, "components": {"schemas": schemas}}


class BackportTests(unittest.TestCase):
    def test_replaces_only_named_schemas_and_redacts_prose(self) -> None:
        vendored = spec(A={"properties": {"x": {}}}, B={"properties": {"y": {}}})
        source = spec(
            A={
                "description": "prose",
                "properties": {"x": {}, "calls": {"type": "integer", "description": "prose"}},
            },
            B={"properties": {"changed": {}}},
        )
        result = backport(vendored, source, ["A"])
        self.assertEqual(
            result,
            spec(
                A={"properties": {"x": {}, "calls": {"type": "integer"}}},
                B={"properties": {"y": {}}},
            ),
        )
        self.assertEqual(vendored["components"]["schemas"]["A"], {"properties": {"x": {}}})

    def test_refuses_unknown_schema(self) -> None:
        with self.assertRaisesRegex(ValueError, "source has no schema A"):
            backport(spec(), spec(), ["A"])

    def test_refuses_reference_the_vendored_spec_lacks(self) -> None:
        source = spec(A={"anyOf": [{"$ref": "#/components/schemas/New"}]}, New={})
        with self.assertRaisesRegex(ValueError, "not vendored.*New"):
            backport(spec(A={}), source, ["A"])
        self.assertIn("New", backport(spec(A={}), source, ["A", "New"])["components"]["schemas"])


if __name__ == "__main__":
    unittest.main()
