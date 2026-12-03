#!/usr/bin/env python3
"""Bounded registry throughput probe; never creates or changes an image tag."""
import base64
import hashlib
import json
import os
import re
import time
import urllib.error
import urllib.parse
import urllib.request


def same_origin(base, location):
    target = urllib.parse.urljoin(base, location)
    if urllib.parse.urlsplit(target)[:2] != urllib.parse.urlsplit(base)[:2]:
        raise ValueError("registry upload redirected to another origin")
    return target


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def probe(registry, repository, username, password, size=4 * 1024 * 1024):
    base = "https://" + registry
    opener = urllib.request.build_opener(NoRedirect())
    basic = "Basic " + base64.b64encode((username + ":" + password).encode()).decode()
    authorization = basic
    try:
        opener.open(base + "/v2/", timeout=10).close()
    except urllib.error.HTTPError as error:
        if error.code != 401:
            raise
        challenge = dict(re.findall(r'(\w+)="([^"]*)"', error.headers.get("WWW-Authenticate", "")))
        realm = same_origin(base, challenge.pop("realm"))
        challenge["scope"] = "repository:" + repository + ":pull,push"
        token_url = realm + ("&" if "?" in realm else "?") + urllib.parse.urlencode(challenge)
        with opener.open(urllib.request.Request(token_url, headers={"Authorization": basic}), timeout=10) as response:
            token = json.load(response)
        authorization = "Bearer " + (token.get("token") or token["access_token"])
    headers = {"Authorization": authorization}
    with opener.open(urllib.request.Request(base + "/v2/" + repository + "/blobs/uploads/", headers=headers, data=b"", method="POST"), timeout=10) as response:
        upload = same_origin(base, response.headers["Location"])
    data = os.urandom(size)
    digest = "sha256:" + hashlib.sha256(data).hexdigest()
    upload += ("&" if "?" in upload else "?") + urllib.parse.urlencode({"digest": digest})
    started = time.monotonic()
    request = urllib.request.Request(upload, headers={**headers, "Content-Type": "application/octet-stream"}, data=data, method="PUT")
    with opener.open(request, timeout=15) as response:
        if response.status != 201:
            raise ValueError("registry did not commit the test blob")
    seconds = time.monotonic() - started
    return {"bytes": size, "seconds": round(seconds, 3), "mib_per_second": round(size / seconds / 1048576, 3)}


def main():
    registry = os.getenv("IMAGE_REGISTRY") or "ghcr.io"
    namespace = os.getenv("IMAGE_NAMESPACE") or os.environ["GITHUB_REPOSITORY_OWNER"].lower()
    username = os.getenv("REGISTRY_USERNAME") or os.environ["GITHUB_ACTOR"]
    password = os.getenv("REGISTRY_PASSWORD") or os.environ["GITHUB_TOKEN"]
    requested = os.getenv("REGISTRY_TRANSFER_MODE") or "auto"
    if requested not in ("auto", "direct", "ssh"):
        raise ValueError("REGISTRY_TRANSFER_MODE must be auto, direct or ssh")
    result = {"registry": registry, "repository": namespace + "/seller-ops-auth", "requested": requested}
    mode = "ssh"
    try:
        result.update(probe(registry, result["repository"], username, password))
        mode = "direct" if result["mib_per_second"] >= 0.5 else "ssh"
    except Exception as error:
        # Exception URLs may contain upload session tokens: log only the type/status.
        result["error"] = type(error).__name__
        if isinstance(error, urllib.error.HTTPError):
            result["http_status"] = error.code
    if requested != "auto":
        mode = requested
    result["mode"] = mode
    print(json.dumps(result), flush=True)
    if os.getenv("GITHUB_OUTPUT"):
        with open(os.environ["GITHUB_OUTPUT"], "a") as stream:
            stream.write("mode=" + mode + "\n")
    if os.getenv("GITHUB_STEP_SUMMARY"):
        with open(os.environ["GITHUB_STEP_SUMMARY"], "a") as stream:
            stream.write("### Registry upload benchmark\n\n```json\n" + json.dumps(result, indent=2) + "\n```\n\n4 MiB random untagged blob; existing tags and business data are unchanged.\n")


if __name__ == "__main__":
    main()
