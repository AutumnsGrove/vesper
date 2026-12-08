"""`vesper-voicebox` entry point."""

from __future__ import annotations

import argparse
import logging


def main() -> None:
    parser = argparse.ArgumentParser(prog="vesper-voicebox")
    parser.add_argument("--host", default="127.0.0.1", help="bind address")
    parser.add_argument("--port", type=int, default=8880, help="bind port")
    parser.add_argument(
        "--cache-dir", default=None, help="models and voices cache (HF_HOME)"
    )
    args = parser.parse_args()

    if args.cache_dir:
        import os

        os.environ.setdefault("HF_HOME", args.cache_dir)

    logging.basicConfig(
        level=logging.INFO, format="%(asctime)s %(levelname)s %(name)s %(message)s"
    )

    import uvicorn

    uvicorn.run(
        "vesper_voicebox.app:app",
        host=args.host,
        port=args.port,
        log_level="info",
    )


if __name__ == "__main__":
    main()
