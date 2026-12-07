"""JSON-lines CLI for the retained Python media downloader.

This module is called by the Go worker via Laravel Go's Process API. It does
not create or own a Telegram Bot instance and can run without BOT_TOKEN.
"""
from __future__ import annotations

import argparse
import asyncio
import ipaddress
import json
import socket
import sys
from pathlib import Path
from urllib.parse import urlsplit

from src.config import get_settings
from src.downloaders.ytdlp import YtDlpDownloader, friendly_error
from src.types.download import MediaFormat


def _emit(payload: dict) -> None:
    # Prefix allows the Go caller to distinguish the final record from logs.
    print("TG_BOT_RESULT=" + json.dumps(payload, ensure_ascii=False), flush=True)


def _is_public_host(hostname: str) -> bool:
    host = hostname.rstrip(".").lower()
    if not host or host == "localhost" or host.endswith((".localhost", ".local", ".internal")):
        return False

    try:
        literal = ipaddress.ip_address(host)
        return literal.is_global
    except ValueError:
        pass

    try:
        addresses = {
            ipaddress.ip_address(item[4][0].split("%", 1)[0])
            for item in socket.getaddrinfo(host, None, type=socket.SOCK_STREAM)
        }
    except (OSError, ValueError):
        return False

    return bool(addresses) and all(address.is_global for address in addresses)


def validate_public_http_url(value: str) -> bool:
    if not value or len(value) > 2048:
        return False
    try:
        parsed = urlsplit(value.strip())
        if parsed.scheme.lower() not in {"http", "https"}:
            return False
        if not parsed.hostname or parsed.username or parsed.password:
            return False
        if parsed.port is not None and not (1 <= parsed.port <= 65535):
            return False
        return _is_public_host(parsed.hostname)
    except ValueError:
        return False


async def _download(args: argparse.Namespace) -> int:
    if not validate_public_http_url(args.url):
        _emit({"ok": False, "error_code": "invalid_or_non_public_url"})
        return 2

    output_dir = Path(args.output_dir).expanduser().resolve()
    output_dir.mkdir(parents=True, exist_ok=True)

    settings = get_settings()
    # Do not allow optional user-supplied in-process code or a headless browser
    # to execute in the constrained prototype worker.
    settings.enable_plugins = False
    settings.enable_browser_fallback = False
    settings.use_browser_cookies = False
    settings.cookies_file = ""

    downloader = YtDlpDownloader()
    result = await downloader.download(
        args.url,
        output_dir,
        MediaFormat(args.format),
        max_height=args.max_height,
    )

    if not result.success or result.output_path is None:
        raw = result.error or "Download failed"
        safe_message = friendly_error(raw)
        # Never return a raw extractor error: it can embed a signed URL.
        allowed_hints = (
            "Age-restricted", "Private video", "Members-only", "Login required",
            "Registered users only", "That quality isn't available",
            "The video is unavailable", "That link isn't a supported media URL",
            "Not found (404)", "Access denied (403)", "Network hiccup",
            "Region-restricted",
        )
        if not any(hint.lower() in safe_message.lower() for hint in allowed_hints):
            safe_message = "The media source could not be downloaded."
        _emit({
            "ok": False,
            "error_code": "download_failed",
            "error": safe_message,
            "platform": result.platform,
        })
        return 1

    output_path = result.output_path.resolve()
    try:
        output_path.relative_to(output_dir)
    except ValueError:
        _emit({"ok": False, "error_code": "output_path_outside_staging"})
        return 3

    stat = output_path.stat()
    thumbnail = None
    if result.thumbnail_path:
        try:
            candidate = result.thumbnail_path.resolve()
            candidate.relative_to(output_dir)
            if candidate.is_file():
                thumbnail = str(candidate)
        except (OSError, ValueError):
            thumbnail = None

    _emit({
        "ok": True,
        "path": str(output_path),
        "file_size": stat.st_size,
        "title": result.title,
        "performer": result.performer,
        "duration": result.duration,
        "platform": result.platform,
        "thumbnail_path": thumbnail,
    })
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description="tgBot Python media processing CLI")
    sub = parser.add_subparsers(dest="command", required=True)
    download = sub.add_parser("download", help="Download one public HTTP(S) media URL")
    download.add_argument("--url", default="")
    download.add_argument("--request-stdin", action="store_true")
    download.add_argument("--output-dir", required=True)
    download.add_argument("--format", choices=[m.value for m in MediaFormat], default=MediaFormat.AUTO.value)
    download.add_argument("--max-height", type=int, default=None)
    args = parser.parse_args()

    if args.command == "download":
        try:
            if args.request_stdin:
                request = json.load(sys.stdin)
                if not isinstance(request, dict) or not isinstance(request.get("url"), str):
                    _emit({"ok": False, "error_code": "invalid_request"})
                    return 2
                args.url = request["url"]
            if not args.url:
                _emit({"ok": False, "error_code": "missing_url"})
                return 2
            return asyncio.run(_download(args))
        except KeyboardInterrupt:
            _emit({"ok": False, "error_code": "cancelled"})
            return 130
        except Exception as exc:
            # Only the exception class is logged/returned; exception text may
            # contain user-controlled URLs or filesystem details.
            _emit({
                "ok": False,
                "error_code": "worker_exception",
                "exception_type": type(exc).__name__,
            })
            return 1
    return 2


if __name__ == "__main__":
    raise SystemExit(main())
