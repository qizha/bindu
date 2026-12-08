from __future__ import annotations

import argparse

from .server import serve


def main() -> None:
    parser = argparse.ArgumentParser(prog="kuasar-e2b-bridge")
    parser.add_argument("--socket", required=True)
    parser.add_argument("--config", required=True)
    args = parser.parse_args()
    serve(args.socket, args.config)


if __name__ == "__main__":
    main()
