"""Keeps hifi-api running and signs it in to Tidal.

This runs inside hifi-api's own, unchanged container. The account's tokens never leave it:
Reedwing only learns the address to open, whether an account is there and its country.
"""

import base64
import json
import os
import re
import subprocess
import sys
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

KEEPER_PORT = 8001
SERVER_PORT = "8000"
DEFAULT_COUNTRY = "US"

# Reedwing puts newer versions of hifi-api here, each in a folder of its own. The file says
# which one to run. Without it, the one in the image runs.
VERSIONS = Path("/programs/hifi-api")
VERSION_FILE = VERSIONS / "version"
INCLUDED_VERSION = os.environ["INCLUDED_HIFI_API"]
INCLUDED_FOLDER = Path("/app")

TOKENS = Path("/tokens/token.json")
# A new sign-in is only used once it has worked, so a failed one changes nothing.
NEW_TOKENS = Path("/tokens/new-token.json")

ADDRESS_PATTERN = re.compile(r"link\.tidal\.com/[A-Z0-9]+")
ADDRESS_WAIT_SECONDS = 15
# Tidal takes an address back after five minutes.
SIGN_IN_SECONDS = 300
LOOK_EVERY_SECONDS = 2


class Server:
    """hifi-api itself. It reads the account only when it starts."""

    def __init__(self):
        self.lock = threading.Lock()
        self.process = None
        self.version = wanted_version()

    def restart(self):
        with self.lock:
            self._stop()
            self._start()

    def look_after(self):
        """Starts it again if it has stopped by itself, or if another version is wanted."""
        with self.lock:
            if self.version != wanted_version():
                self._stop()
            if not self._is_running():
                self._start()

    def is_running(self):
        with self.lock:
            return self._is_running()

    def _is_running(self):
        return self.process is not None and self.process.poll() is None

    def _start(self):
        self.version = wanted_version()
        if not TOKENS.exists():
            return
        command = [sys.executable, "-m", "uvicorn", "main:app", "--host", "0.0.0.0", "--port", SERVER_PORT,
                   "--no-access-log"]
        environment = {"TOKEN_FILE": str(TOKENS), "COUNTRY_CODE": country() or DEFAULT_COUNTRY}
        self.process = subprocess.Popen(command, **place_of(self.version, environment))

    def _stop(self):
        if self.process is not None:
            self.process.kill()
            self.process.wait()
            self.process = None


class SignIn:
    """One run of hifi-api's own sign-in script."""

    def __init__(self, server):
        self.server = server
        self.address = ""
        self.has_address = threading.Event()
        NEW_TOKENS.unlink(missing_ok=True)
        environment = {"TOKEN_FILE": str(NEW_TOKENS), "PYTHONUNBUFFERED": "1", "COLUMNS": "400"}
        self.process = subprocess.Popen(
            [sys.executable, "tidal_auth/tidal_auth.py"], **place_of(server.version, environment), text=True,
            stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
        self.timer = threading.Timer(SIGN_IN_SECONDS, self.cancel)
        self.timer.daemon = True
        self.timer.start()
        threading.Thread(target=self._follow, daemon=True).start()

    def is_waiting(self):
        return self.process.poll() is None

    def cancel(self):
        self.process.kill()

    def _follow(self):
        # The script also prints the account's tokens, so nothing but the address is passed on.
        for line in self.process.stdout:
            found = ADDRESS_PATTERN.search(line)
            if found and not self.address:
                self.address = "https://" + found.group()
                self.has_address.set()
        self.process.wait()
        self.timer.cancel()
        self.has_address.set()

        if NEW_TOKENS.exists():
            NEW_TOKENS.replace(TOKENS)
            self.server.restart()


class Keeper:
    def __init__(self):
        self.server = Server()
        self.lock = threading.Lock()
        self.sign_in = None

    def state(self):
        sign_in = self.sign_in
        is_waiting = sign_in is not None and sign_in.is_waiting()
        return {
            "isSignedIn": TOKENS.exists(),
            "country": country(),
            "signInAddress": sign_in.address if is_waiting else "",
            "versions": {"hifi-api": self.server.version},
            "isRunning": self.server.is_running(),
        }

    def start_sign_in(self):
        with self.lock:
            if self.sign_in is None or not self.sign_in.is_waiting():
                self.sign_in = SignIn(self.server)
            self.sign_in.has_address.wait(ADDRESS_WAIT_SECONDS)
            return bool(self.sign_in.address) and self.sign_in.is_waiting()

    def end_sign_in(self):
        """Stops waiting for someone to sign in, or else signs out."""
        with self.lock:
            if self.sign_in is not None and self.sign_in.is_waiting():
                self.sign_in.cancel()
                self.sign_in.process.wait()
                return
            TOKENS.unlink(missing_ok=True)
            self.server.restart()


def wanted_version():
    try:
        added = VERSION_FILE.read_text().strip()
    except OSError:
        return INCLUDED_VERSION
    # Both say when they were built, such as 20260808.213532.
    is_usable = re.fullmatch(r"\d{8}\.\d{6}", added) and (VERSIONS / added).is_dir()
    return added if is_usable and added > INCLUDED_VERSION else INCLUDED_VERSION


def place_of(version, environment):
    """Where to run a version, and with which packages."""
    if version == INCLUDED_VERSION:
        return {"cwd": INCLUDED_FOLDER, "env": os.environ | environment}
    folder = VERSIONS / version
    return {"cwd": folder / "app", "env": os.environ | environment | {"PYTHONPATH": str(folder / "packages")}}


def country():
    """The account's country is written in its token."""
    try:
        token = json.loads(TOKENS.read_text())[0]["access_token"]
        claims = token.split(".")[1]
        padding = "=" * (-len(claims) % 4)
        found = json.loads(base64.urlsafe_b64decode(claims + padding))["cc"]
    except (OSError, ValueError, KeyError, IndexError):
        return ""
    return found if re.fullmatch("[A-Z]{2}", found) else ""


def handler_for(keeper):
    class Handler(BaseHTTPRequestHandler):
        def do_GET(self):
            if self.path != "/state":
                self.send_error(404)
                return
            self.answer(200)

        def do_POST(self):
            if self.path != "/sign-in":
                self.send_error(404)
                return
            self.answer(200 if keeper.start_sign_in() else 502)

        def do_DELETE(self):
            if self.path != "/sign-in":
                self.send_error(404)
                return
            keeper.end_sign_in()
            self.answer(200)

        def answer(self, status):
            body = json.dumps(keeper.state()).encode()
            self.send_response(status)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, *_):
            pass

    return Handler


def main():
    keeper = Keeper()
    calls = ThreadingHTTPServer(("0.0.0.0", KEEPER_PORT), handler_for(keeper))
    threading.Thread(target=calls.serve_forever, daemon=True).start()
    while True:
        keeper.server.look_after()
        time.sleep(LOOK_EVERY_SECONDS)


if __name__ == "__main__":
    main()
