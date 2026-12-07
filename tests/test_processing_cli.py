"""Tests for the isolated Python CLI boundary."""

from processing.python_media import validate_public_http_url


def test_rejects_non_http_schemes():
    assert not validate_public_http_url("file:///etc/passwd")
    assert not validate_public_http_url("ftp://example.com/file")


def test_rejects_missing_host_and_userinfo():
    assert not validate_public_http_url("https:///path")
    assert not validate_public_http_url("https://user:pass@example.com/file")


def test_rejects_local_hostnames():
    assert not validate_public_http_url("http://localhost:8080")
    assert not validate_public_http_url("http://metadata.internal/latest")
    assert not validate_public_http_url("http://printer.local/")


def test_rejects_private_and_loopback_ip_literals():
    assert not validate_public_http_url("http://127.0.0.1/")
    assert not validate_public_http_url("http://10.0.0.2/")
    assert not validate_public_http_url("http://192.168.1.1/")
    assert not validate_public_http_url("http://169.254.169.254/")


def test_rejects_oversized_url():
    assert not validate_public_http_url("https://example.com/" + "a" * 2048)
