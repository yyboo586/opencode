#!/usr/bin/env python3
"""方波 = 正弦波叠加的可视化（零依赖，终端字符画）。

傅里叶的结论：方波 = sin(x) + sin(3x)/3 + sin(5x)/5 + sin(7x)/7 + ...
（只有奇次谐波，幅度按次数的倒数衰减）

本脚本画出叠加项数 1 → 4 → 16 三个阶段，看曲线如何逐渐"长成"方波。
理想方波参考线用 "." 画出，叠加曲线用 "*" 画出，"|" 是画布边界。

运行：python3 square-wave.py
"""

import math

WIDTH, HEIGHT = 100, 31   # 画布：100 列 × 31 行
Y_MAX = 1.5               # 值域 [-1.5, +1.5]，每行 0.1
PERIODS = 2               # 横向画 2 个周期


def square_harmonics(t, n_terms):
    """方波傅里叶级数前 n_terms 项在 t 处的叠加值。

    入参 t：横坐标，单位是"周期"（t=1 即走过一个完整方波周期）。
    入参 n_terms：参与叠加的谐波项数（第 k 项 = sin(2π·(2k+1)·t)/(2k+1)）。
    返回：叠加后的瞬时值，理论范围约 [-1.18, +1.18]（含吉布斯过冲）。
    """
    return sum(
        math.sin(2 * math.pi * (2 * k + 1) * t) / (2 * k + 1)
        for k in range(n_terms)
    )


def square_wave_ref(t):
    """理想方波在 t 处的参考值：每个周期前半段 +1，后半段 -1。"""
    return 1.0 if (t % 1.0) < 0.5 else -1.0


def row_of(y):
    """纵坐标 y 映射到画布行号（0 = 最顶行 y=Y_MAX）。"""
    return round((Y_MAX - y) / (2 * Y_MAX) * (HEIGHT - 1))


def render(n_terms):
    """渲染叠加 n_terms 项谐波后的画布，返回多行字符串。"""
    canvas = [[" "] * WIDTH for _ in range(HEIGHT)]

    # 先画理想方波参考线（.），再画叠加曲线（*，覆盖同格的点）
    for col in range(WIDTH):
        t = col / WIDTH * PERIODS
        canvas[row_of(square_wave_ref(t))][col] = "."
        canvas[row_of(square_harmonics(t, n_terms))][col] = "*"

    labels = {row_of(1.0): "+1", row_of(0.0): " 0", row_of(-1.0): "-1"}
    out = []
    for r in range(HEIGHT):
        tag = labels.get(r, "   ")
        out.append(f"{tag} |{''.join(canvas[r])}|")
    out.append("    +" + "-" * WIDTH + "+")
    return "\n".join(out)


PANELS = [
    (1, "只有 sin(x)：矮胖圆滑的波浪，离方波很远"),
    (4, "顶部开始变平，边沿变陡，但离目标还有距离"),
    (16, "已经很方；平台上的细小波纹是项数有限的截断误差"),
]

print("方波 = sin(x) + sin(3x)/3 + sin(5x)/5 + ...（点线 = 理想方波，星号 = 叠加结果）\n")
for n, note in PANELS:
    print(f"── {n} 项叠加：{note}")
    print(render(n))
    print()

print("读图要点：")
print("1. 项数越多：顶越平、边越陡，平台越贴近 ±1 参考线。")
print("2. 平台波纹随项数增多而变小，但永远不完全是平的（截断误差）。")
print("3. 在真实坐标系里，每个跳变处还有一个约 9% 的过冲尖峰（吉布斯现象），")
print("   加再多项也不会消失；字符画一格 0.1，太粗，画不出来。")
print("4. 结论：方波不是'另一种波形'，它就是无穷多个正弦波叠加出来的形状。")
