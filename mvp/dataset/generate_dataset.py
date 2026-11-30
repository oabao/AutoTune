#!/usr/bin/env python3
"""
RSI MVP 测试集生成器
生成一个真实的 CSV 交易数据文件，作为被调优目标程序的输入（workload + dataset）。
固定随机种子，保证测试集可复现（同一 seed 生成的数据完全一致）。

用法:
    python3 generate_dataset.py [--rows 3000000] [--out transactions.csv] [--seed 42]

字段:
    user_id   整数     用户 ID（约 100 万不同用户）
    amount    浮点     交易金额（0.01 ~ 9999.99，长尾分布）
    category  字符串   交易分类（8 个固定分类，用于 group-by 聚合）
    ts        整数     时间戳（模拟一段时间内的交易）
"""
import argparse
import csv
import random
import sys

CATEGORIES = ["food", "transport", "shopping", "entertainment",
              "housing", "medical", "education", "digital"]


def generate(rows, out_path, seed):
    rng = random.Random(seed)
    # 用确定性伪随机生成，避免逐行调用 random 的昂贵开销，这里直接流式写文件
    with open(out_path, "w", newline="") as f:
        w = csv.writer(f)
        w.writerow(["user_id", "amount", "category", "ts"])
        base_ts = 1_700_000_000
        for i in range(rows):
            user_id = rng.randint(1, 1_000_000)
            # 长尾金额：多数小额，少数大额
            if rng.random() < 0.9:
                amount = round(rng.uniform(0.01, 100.0), 2)
            else:
                amount = round(rng.uniform(100.0, 9999.99), 2)
            category = CATEGORIES[rng.randint(0, len(CATEGORIES) - 1)]
            ts = base_ts + rng.randint(0, 86_400 * 30)
            w.writerow([user_id, amount, category, ts])
            if (i + 1) % 1_000_000 == 0:
                print(f"  已生成 {i + 1:,} 行 ...", file=sys.stderr)
    print(f"测试集生成完成: {out_path}（{rows:,} 行）", file=sys.stderr)


if __name__ == "__main__":
    ap = argparse.ArgumentParser()
    ap.add_argument("--rows", type=int, default=3_000_000)
    ap.add_argument("--out", type=str, default="transactions.csv")
    ap.add_argument("--seed", type=int, default=42)
    args = ap.parse_args()
    generate(args.rows, args.out, args.seed)
