#!/usr/bin/env python3
"""Read-only Minter Explorer analytics."""

import argparse
import csv
import json
import sys
import time
from collections import defaultdict
from datetime import datetime, timedelta, timezone
from urllib.error import HTTPError, URLError
from urllib.parse import urlencode
from urllib.request import Request, urlopen

EXPLORER_API = "https://explorer-api.minter.network/api/v2"
TRADE_TYPES = {2, 4, 23, 24, 25}


def request_json(path, params, retries=4):
    url = f"{EXPLORER_API}/{path}?{urlencode(params, doseq=True)}"
    last_error = None
    for attempt in range(retries):
        try:
            request = Request(url, headers={"User-Agent": "minter-pools-ar-analytics/1.0"})
            with urlopen(request, timeout=45) as response:
                return response.status, json.load(response)
        except HTTPError as error:
            if error.code == 404:
                return error.code, {}
            last_error = error
        except (URLError, TimeoutError) as error:
            last_error = error
        time.sleep(1.5 * (attempt + 1))
    raise RuntimeError(f"request failed: {url}: {last_error}")


def parse_time(value):
    return datetime.fromisoformat(value.replace("Z", "+00:00"))


def decimal(value):
    try:
        return float(str(value).strip())
    except (TypeError, ValueError):
        return 0.0


def add_volume(stats, symbol, field, value):
    stats[symbol][field] += value
    stats[symbol]["total_volume"] += value


def aggregate_transaction(stats, transaction):
    data = transaction.get("data") or {}
    sequence = data.get("coins") or []
    if len(sequence) >= 2:
        symbols = set()
        for sold, bought in zip(sequence, sequence[1:]):
            add_volume(stats, sold["symbol"], "sold_volume", decimal(sold.get("amount")))
            add_volume(stats, bought["symbol"], "bought_volume", decimal(bought.get("amount")))
            symbols.update((sold["symbol"], bought["symbol"]))
        for symbol in symbols:
            stats[symbol]["transactions"] += 1
        return

    for key, field, value_key in (
        ("coin_to_sell", "sold_volume", "value_to_sell"),
        ("coin_to_buy", "bought_volume", "value_to_buy"),
    ):
        coin = data.get(key)
        if coin:
            add_volume(stats, coin["symbol"], field, decimal(data.get(value_key)))
            stats[coin["symbol"]]["transactions"] += 1


def volume_command(args):
    start = parse_time(args.start) if args.start else datetime.now(timezone.utc) - timedelta(days=args.days)
    end = parse_time(args.end) if args.end else datetime.now(timezone.utc)
    stats = defaultdict(lambda: {
        "transactions": 0, "sold_volume": 0.0,
        "bought_volume": 0.0, "total_volume": 0.0,
    })
    trade_count = 0
    page = 1

    while page <= args.max_pages:
        _, payload = request_json("transactions", {"page": page})
        transactions = (payload or {}).get("data") or []
        if not transactions:
            break
        oldest = parse_time(transactions[-1]["timestamp"])
        for transaction in transactions:
            timestamp = parse_time(transaction["timestamp"])
            if start <= timestamp <= end and transaction.get("type") in TRADE_TYPES:
                aggregate_transaction(stats, transaction)
                trade_count += 1
        if oldest < start:
            break
        page += 1
        if args.delay:
            time.sleep(args.delay)

    rows = [
        {"symbol": symbol, "transactions": values["transactions"],
         "sold_volume": values["sold_volume"], "bought_volume": values["bought_volume"],
         "total_volume": values["total_volume"]}
        for symbol, values in stats.items()
    ]
    rows.sort(key=lambda row: row["total_volume"], reverse=True)
    with open(args.output, "w", newline="") as handle:
        writer = csv.DictWriter(handle, fieldnames=rows[0].keys() if rows else ["symbol"])
        writer.writeheader()
        writer.writerows(rows)

    print(f"period: {start.isoformat()} .. {end.isoformat()}")
    print(f"trading transactions: {trade_count}")
    print(f"coins: {len(rows)}")
    print(f"csv: {args.output}")
    for row in rows[:args.top]:
        print(f"{row['symbol']:14} tx={row['transactions']:5} volume={row['total_volume']:.6f}")


def routes_command(args):
    with open(args.output, "w", newline="") as handle:
        fields = ["coin", "amount", "status", "route", "amount_in", "amount_out", "error"]
        writer = csv.DictWriter(handle, fieldnames=fields)
        writer.writeheader()
        for coin in args.coins:
            for amount in args.amounts:
                try:
                    status_code, payload = request_json(
                        f"pools/coins/{coin}/{coin}/estimate",
                        {"type": "output", "amount": str(int(amount * 10**18))},
                    )
                    route = "-".join(item.get("symbol", "") for item in payload.get("coins", []))
                    amount_in = payload.get("amount_in", "")
                    amount_out = payload.get("amount_out", "")
                    if status_code == 200 and route and amount_in and amount_out:
                        status = "route"
                        error = ""
                    elif status_code == 404 or not payload:
                        status = "no_route"
                        error = ""
                    else:
                        status = "api_error"
                        error = f"HTTP {status_code} or incomplete estimate"
                except Exception as error_object:
                    route, amount_in, amount_out = "", "", ""
                    status, error = "error", str(error_object)
                writer.writerow({"coin": coin, "amount": amount, "status": status,
                                 "route": route, "amount_in": amount_in,
                                 "amount_out": amount_out, "error": error})
                print(f"{coin:14} amount={amount:g} status={status:8} route={route or '-'}")
    print(f"csv: {args.output}")


def build_parser():
    parser = argparse.ArgumentParser(description=__doc__)
    subparsers = parser.add_subparsers(dest="command", required=True)
    volume = subparsers.add_parser("volume", help="aggregate trading volume")
    volume.add_argument("--days", type=int, default=60)
    volume.add_argument("--start", help="UTC ISO timestamp")
    volume.add_argument("--end", help="UTC ISO timestamp")
    volume.add_argument("--max-pages", type=int, default=1000)
    volume.add_argument("--delay", type=float, default=0.15)
    volume.add_argument("--top", type=int, default=20)
    volume.add_argument("--output", default="minter_volume.csv")
    volume.set_defaults(function=volume_command)
    routes = subparsers.add_parser("routes", help="check swap routes; amounts are target output amounts")
    routes.add_argument("coins", nargs="+", help="coin symbols")
    routes.add_argument("--amounts", type=float, nargs="+", default=[100, 300, 1000, 3000, 10000])
    routes.add_argument("--output", default="minter_routes.csv")
    routes.set_defaults(function=routes_command)
    return parser


if __name__ == "__main__":
    arguments = build_parser().parse_args()
    try:
        arguments.function(arguments)
    except KeyboardInterrupt:
        sys.exit("interrupted")
