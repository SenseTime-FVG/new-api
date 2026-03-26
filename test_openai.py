from __future__ import annotations

import argparse
import concurrent.futures
import os
import statistics
import sys
import threading
import time

from dotenv import load_dotenv
from openai import OpenAI


_thread_local = threading.local()


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Simple concurrent OpenAI API load test")
    parser.add_argument(
        "--requests",
        type=int,
        default=int(os.getenv("TOTAL_REQUESTS", "100")),
        help="Total number of requests to send",
    )
    parser.add_argument(
        "--concurrency",
        type=int,
        default=int(os.getenv("CONCURRENCY", "10")),
        help="Number of concurrent workers",
    )
    parser.add_argument(
        "--prompt",
        default=os.getenv("OPENAI_PROMPT", "Reply with exactly: openai api ok"),
        help="Prompt to send",
    )
    return parser.parse_args()


def get_client(client_kwargs: dict[str, str]) -> OpenAI:
    client = getattr(_thread_local, "client", None)
    if client is None:
        client = OpenAI(**client_kwargs)
        _thread_local.client = client
    return client


def send_request(index: int, client_kwargs: dict[str, str], model: str, prompt: str) -> dict[str, object]:
    started_at = time.perf_counter()
    try:
        client = get_client(client_kwargs)
        response = client.responses.create(
            model=model,
            input=prompt,
            instructions="You are a personal assistant running inside OpenClaw.\n## Tooling\nToo"
        )
        latency = time.perf_counter() - started_at
        return {
            "index": index,
            "ok": True,
            "latency": latency,
            "response_id": response.id,
        }
    except Exception as exc:  # noqa: BLE001
        latency = time.perf_counter() - started_at
        return {
            "index": index,
            "ok": False,
            "latency": latency,
            "error": str(exc),
        }


def main() -> int:
    load_dotenv()
    args = parse_args()

    api_key = os.getenv("OPENAI_API_KEY")
    if not api_key:
        print("Missing OPENAI_API_KEY. Set it in the shell or .env first.", file=sys.stderr)
        return 1

    client_kwargs: dict[str, str] = {"api_key": api_key}
    base_url = os.getenv("OPENAI_BASE_URL")
    if base_url:
        client_kwargs["base_url"] = base_url

    model = os.getenv("OPENAI_MODEL", "gpt-4.1-mini")
    total_requests = args.requests
    concurrency = args.concurrency
    prompt = args.prompt

    if total_requests <= 0:
        print("--requests must be greater than 0", file=sys.stderr)
        return 1
    if concurrency <= 0:
        print("--concurrency must be greater than 0", file=sys.stderr)
        return 1

    print(f"model={model}")
    if base_url:
        print(f"base_url={base_url}")
    print(f"total_requests={total_requests}")
    print(f"concurrency={concurrency}")

    started_at = time.perf_counter()
    results: list[dict[str, object]] = []
    completed = 0

    with concurrent.futures.ThreadPoolExecutor(max_workers=concurrency) as executor:
        futures = [
            executor.submit(send_request, i + 1, client_kwargs, model, prompt)
            for i in range(total_requests)
        ]
        for future in concurrent.futures.as_completed(futures):
            result = future.result()
            results.append(result)
            completed += 1
            if completed % max(1, total_requests // 10) == 0 or completed == total_requests:
                print(f"progress={completed}/{total_requests}")

    total_duration = time.perf_counter() - started_at

    success_results = [item for item in results if item["ok"]]
    failure_results = [item for item in results if not item["ok"]]
    latencies = [float(item["latency"]) for item in results]

    print("")
    print("summary")
    print(f"success={len(success_results)}")
    print(f"failed={len(failure_results)}")
    print(f"total_duration_sec={total_duration:.2f}")
    print(f"throughput_rps={len(results) / total_duration:.2f}")
    print(f"avg_latency_sec={statistics.mean(latencies):.2f}")
    print(f"p50_latency_sec={statistics.median(latencies):.2f}")
    if len(latencies) >= 20:
        print(f"p95_latency_sec={statistics.quantiles(latencies, n=100)[94]:.2f}")
    print(f"max_latency_sec={max(latencies):.2f}")

    if failure_results:
        print("")
        print("sample_errors")
        for item in failure_results[:10]:
            print(f"request={item['index']} latency_sec={float(item['latency']):.2f} error={item['error']}")
        return 2

    return 0


if __name__ == "__main__":
    raise SystemExit(main())
