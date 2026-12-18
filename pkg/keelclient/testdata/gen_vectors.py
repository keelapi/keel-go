"""Write legacy_and_offline_vectors.json for permit_authorization_test.go.

Run with a Python that has rfc8785 and cryptography (keel-api's venv has both):

    python pkg/keelclient/testdata/gen_vectors.py

Binding v9 and v4 vectors are derived from keel-api's v10 fixtures
(binding_v10_keel_api_7b86aadf3.json): the same payload without
decision_context. They are signed the way keel-api signs every binding:
Ed25519 over the ASCII hex SHA-256 of the canonical bytes (RFC 8785 for
v5 and later, sorted compact JSON with ensure_ascii=False for v1 to v4).
TEST KEY ONLY: the seed is 0x10 * 32, as in the v10 fixtures.

The offline records follow keel-api 0926e6b39
app/services/offline_observations.py (observation_to_payload) and the
keel-permit permit-decision-context-v2 offline vectors.
"""

import base64
import copy
import hashlib
import json
from pathlib import Path

import rfc8785
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey

HERE = Path(__file__).resolve().parent
KEY = Ed25519PrivateKey.from_private_bytes(bytes([0x10]) * 32)


def legacy_canonical(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":"), ensure_ascii=False).encode("utf-8")


def sign(version, payload):
    canonical = legacy_canonical(payload) if version in {"v1", "v2", "v3", "v4"} else rfc8785.dumps(payload)
    digest = hashlib.sha256(canonical).hexdigest()
    signature = "ed25519:" + base64.b64encode(KEY.sign(digest.encode("ascii"))).decode("ascii")
    return {
        "binding_version": version,
        "binding_key_id": payload["binding_key_id"],
        "binding_canonical_hash": digest,
        "binding_signature": signature,
        "canonical_binding_payload": payload,
    }


def without_context(payload, version):
    out = copy.deepcopy(payload)
    out.pop("decision_context", None)
    out["binding_version"] = version
    return out


v10 = {v["id"]: v for v in json.loads((HERE / "binding_v10_keel_api_7b86aadf3.json").read_text())["vectors"]}

v9_allow = without_context(v10["v10-allow"]["canonical_payload"], "v9")
v9_deny = without_context(v10["v10-deny"]["canonical_payload"], "v9")
# Characters a naive re-encoder changes: HTML escapes, non-ASCII, a
# control character, a float and a nested timestamp in tool arguments.
v9_deny["reason"] = "policy_deny <script>&amp; caf\u00e9 \u2028 tab\t"
v9_deny["constraints"] = {"max_cost_usd": 0.1, "ratio": 1e-7, "big": 1e21,
                          "tool_args": {"timestamp": "2026-12-17T14:02:11Z", "request_id": "r-1"}}
v4_allow = {
    "binding_version": "v4",
    "binding_key_id": v9_allow["binding_key_id"],
    "permit_id": "00000000-0000-0000-0000-000000000044",
    "project_id": v9_allow["project_id"],
    "decision": "allow",
    "reason": "policy_allow caf\u00e9",
    "issued_at": v9_allow["issued_at"],
    "constraints": {"note": "<legacy>"},
}

offline_context = {
    "context_version": "keel.permit_decision_context.v2",
    "record_purpose": "offline_observation",
    "mode": "offline",
    "evaluated_by": {"kind": "site_enforcer", "enforcer_id": "enf_test_1", "site": "site-a"},
    "environment": {
        "deployment_class": {"value": "unknown", "reported_by": "site"},
        "project_mode": {"value": "live", "reported_by": "site"},
        "credential_class": {"value": "not_applicable", "reported_by": "site"},
    },
    "authority": {
        "kind": "keel_signed_lease",
        "reference": {"lease_id": "00000000-0000-0000-0000-0000000000a1",
                      "lease_digest": "sha256:" + "c" * 64, "lease_epoch": 3},
        "issuer": "keel-api",
        "key_id": "79fb38ef414ebed5",
    },
    "policy_reference": {"policy_id": "pol_7f3a", "policy_revision": 12, "policy_digest": "sha256:" + "a" * 64},
    "time": {
        "decision": {"kind": "site_reported_bounds", "not_before": "2026-12-17T14:00:00Z",
                     "not_after": "2026-12-17T14:05:00Z", "reported_by": "site", "clock_source": "site_clock"},
        "recorded_at": "2026-12-17T15:00:00Z",
    },
    "connection": {"path": "lease", "last_contact": {"status": "unknown"}},
    "anchor": {"kind": "file"},
    "software": {"component": "site_enforcer", "version": "0.0.0-test", "digest": "sha256:" + "d" * 64,
                 "assurance": "self_reported", "reported_by": "site"},
    "status": {"disposition": "allow", "effective_result": "allowed_by_site_under_lease", "accounting": "counted"},
    "approval": {"source": "within_lease"},
}

observation_payload = {
    "type": "keel.offline_observation.v1",
    "purpose": "offline_observation",
    "id": "00000000-0000-0000-0000-0000000000b1",
    "project": v9_allow["project_id"],
    "source": "offline/00000000-0000-0000-0000-0000000000a1/7",
    "lease_id": "00000000-0000-0000-0000-0000000000a1",
    "lease_digest": "sha256:" + "c" * 64,
    "sequence": 7,
    "entry_digest": "sha256:" + "e" * 64,
    "status": "offline_observed",
    "observed_decision": "allow",
    "reason": "policy_allow",
    "holder": "agent-1",
    "holder_proof": "verified",
    "enforcer": "enf_test_1",
    "site": "site-a",
    "epoch": 3,
    "site_time": {"lower": 1766000000000, "upper": 1766000300000},
    "accepted_at": 1766003600000,
    "charge": {"kind": "settled", "calls": 1, "ledger_event_id": "00000000-0000-0000-0000-0000000000c1"},
    "execution": "not_checked",
    "issuer_key_id": "79fb38ef414ebed5",
}
observation_record = {
    "payload": observation_payload,
    "signature": base64.b64encode(KEY.sign(rfc8785.dumps(observation_payload))).decode("ascii"),
}
observation_read_view = {
    "id": observation_payload["id"],
    "object": "offline_observation",
    "status": "offline_observed",
    "mode": "offline",
    "source": observation_payload["source"],
    "lease_id": observation_payload["lease_id"],
    "sequence": 7,
    "observed_decision": "allow",
    "reason": "policy_allow",
    "holder_verified": True,
    "charge": observation_payload["charge"],
    "site_time": observation_payload["site_time"],
    "accepted_at": "2026-12-17T15:00:00+00:00",
    "summary": "Allowed by site under lease. Execution unchecked.",
    "signed_by": "Signed by site enforcer",
    "revocation": "current status unknown",
    "authorizes_online": False,
    "lease_dispute": None,
    "record": observation_record,
    "record_digest": "sha256:" + hashlib.sha256(rfc8785.dumps(observation_payload)).hexdigest(),
    "signing_key_id": "79fb38ef414ebed5",
}

# A v10 payload whose signed decision context says offline. keel-api never
# issues this online; a client must refuse it even with a valid signature.
v10_offline_payload = copy.deepcopy(v10["v10-allow"]["canonical_payload"])
v10_offline_payload["decision_context"] = offline_context

# An older offline demonstration row stored as a Permit: status
# offline_observed and the unversioned context in constraints.
legacy_offline_permit = {
    "permit_id": "00000000-0000-0000-0000-0000000000d1",
    "project_id": v9_allow["project_id"],
    "decision": "allow",
    "status": "offline_observed",
    "binding_version": "v7",
    "constraints": {"decision_context": {"mode": "offline", "approval": "within_lease"}},
}

out = {
    "note": "Generated by gen_vectors.py from binding_v10_keel_api_7b86aadf3.json. TEST KEY ONLY (seed 0x10*32).",
    "binding_public_key": base64.b64encode(KEY.public_key().public_bytes_raw()).decode("ascii"),
    "bindings": {
        "v9-allow": sign("v9", v9_allow),
        "v9-deny": sign("v9", v9_deny),
        "v4-allow": sign("v4", v4_allow),
        "v10-offline-context": sign("v10", v10_offline_payload),
    },
    "offline": {
        "observation-read-view": observation_read_view,
        "observation-signed-record": observation_record,
        "decision-context-offline": offline_context,
        "legacy-offline-permit": legacy_offline_permit,
    },
}
(HERE / "legacy_and_offline_vectors.json").write_text(json.dumps(out, indent=2, ensure_ascii=False) + "\n")
