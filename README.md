# minter-pools-ar
Minter Pools Arb
started at: 24.02.2025

##crontab from server

""#Minter
""#*/7 * * * *    cd /root/minter-pools-ar/ && ./minter search 2>&1 | tee -a /root/minter-pools-ar/search_log
""* * * * *       cd /root/minter-pools-ar/ && ./minter search-web 2>&1 | tee -a /root/minter-pools-ar/search_web_log
""*/3 * * * *     cd /root/minter-pools-ar/ && ./minter search-web-other 2>&1 | tee -a /root/minter-pools-ar/search_web_log_other

## Analytics

The read-only helper `scripts/minter_analytics.py` analyzes the public Minter Explorer API. It does not load `PASS_PHRASE`, create a wallet, sign transactions, or send transactions.

```bash
# Volume for the last 60 days
python3 scripts/minter_analytics.py volume

# Explicit period and output file
python3 scripts/minter_analytics.py volume \
  --start 2026-05-28T00:00:00Z \
  --end 2026-07-28T23:59:59Z \
  --output /tmp/minter_volume.csv

# Check routes for candidate coins
python3 scripts/minter_analytics.py routes \
  BIX CASHBSC EVOLUTION DAIQUIRI QUOTA BVSD COFOUNDER METAGARDEN MOON MARS2043 ISLAND
```

The volume command includes `SellCoin`, `BuyCoin`, `SellSwapPool`, `BuySwapPool`, and `SellAllSwapPool`, while excluding `Multisend`. For multi-hop swaps, every route leg is included. Volumes are reported in native units of each coin as sold volume plus bought volume; they are not converted to BIP or USD.

The routes command checks whether Explorer returns a non-empty route and estimate for each coin/amount pair. Amounts are target output amounts because the endpoint uses `type=output`; `amount_in` in the CSV shows how much the route needs to spend. HTTP/API failures are reported separately from `no_route`. A route is not proof of profitability: commission, slippage, price impact, and liquidity still need to be checked before trading.
