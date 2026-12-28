# Cube Crafter Discord Bot

**Note**: This is the Go rewrite of the [Python bot](https://github.com/timmy0402/cube-crafter). It has served production since December 2026.

[![Servers](https://img.shields.io/badge/dynamic/json?label=Servers&query=%24.stats.guilds&url=https%3A%2F%2Fdiscordbotlist.com%2Fapi%2Fv1%2Fbots%2F1197268536918278236&color=blue&logo=discord)](https://discordbotlist.com/bots/cube-crafter)
[![Go Version](https://img.shields.io/badge/Go-1.27.5-00ADD8?logo=go&logoColor=white)](https://go.dev/dl/)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)

**Cube Crafter** is a high-performance Discord bot designed for the cubing community. It provides official WCA scrambles, visual cube representations, and a robust personal timing system directly within your Discord server.

[**Visit Official Website**](https://cubecrafter.app) | [**Invite Bot**](https://discord.com/api/oauth2/authorize?client_id=1197268536918278236&permissions=2147483648&scope=bot%20applications.commands)

---

## Key Features

- **WCA Scrambles:** Generate high-quality scrambles for all official WCA puzzles (2x2 - 7x7, Megaminx, Pyraminx, etc.).
- **Visual Representations:** Every scramble comes with a 2D image of the scrambled state to help you verify your scramble.
- **Personal Stopwatch:** Time your solves with an interactive stopwatch view.
- **Solve History:** Track your progress with a database-backed history system.
- **WCA Averages:** Automatically calculates **Average of 5 (Ao5)** and **Average of 12 (Ao12)** according to WCA standards (removing best/worst solves).
- **Per-Puzzle Tracking:** Keeps your history organized by puzzle type. Full solve history is retained; `/time` shows your 15 most recent solves.
- **Algorithm Library:** Access OLL and PLL algorithm guides with visual aids.
- **Daily Competition:** Compete with friends in your sever with unique daily scramble. Reminder also can be opt-in

---

## 
Commands

| Command | Description |
| :--- | :--- |
| `/scramble [puzzle]` | Generates a scramble and visual for the specified puzzle. |
| `/sessions [puzzle] [count]` | Generates multiple scrambles of the same NxN puzzle (max count varies by size: 10 for 2x2–4x4, 7 for 5x5, 6 for 6x6, 5 for 7x7). |
| `/solve [puzzle] [scramble]` | Finds a solution for a scramble (2x2, 3x3, pyraminx or skewb). Only you see it. |
| `/check [puzzle] [scramble] [solution]` | Tells you whether your solution solves a scramble, for every puzzle. Only you see it. |
| `/stopwatch [puzzle]` | Launches an interactive timer to record a new solve. |
| `/time [puzzle]` | Displays your 15 most recent solves and current averages for a puzzle. |
| `/delete_time [id]` | Removes a specific solve from your history using its TimeID. |
| `/oll [group]` | View OLL algorithms with visual guides and pagination. |
| `/pll [group]` | View PLL algorithms with visual guides and pagination. |
| `/train [set] [case]` | Practice PLL, OLL or F2L cases with scrambles that lead to them. Without a case, you get random ones. |
| `/daily` | View the daily scramble with timer. |
| `/reminder` | Opt-in to daily reminder on your timezone. |
| `/leaderboard` | View the ranking of daily solve in current server. |
| `/invite` | Generates invite link. |

---
