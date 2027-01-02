# Cube Crafter Discord Bot

[![Servers](https://img.shields.io/badge/dynamic/json?label=Servers&query=%24.stats.guilds&url=https%3A%2F%2Fdiscordbotlist.com%2Fapi%2Fv1%2Fbots%2F1197268536918278236&color=blue&logo=discord)](https://discordbotlist.com/bots/cube-crafter)
[![Go Version](https://img.shields.io/badge/Go-1.27.5-00ADD8?logo=go&logoColor=white)](https://go.dev/dl/)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)

**Cube Crafter** is a high-performance Discord bot designed for the cubing community. It provides official WCA scrambles, visual cube representations, and a robust personal timing system directly within your Discord server.

[**Visit Official Website**](https://cubecrafter.app) | [**Invite Bot**](https://discord.com/api/oauth2/authorize?client_id=1197268536918278236&permissions=2147483648&scope=bot%20applications.commands)

---

## Key Features

- **WCA Scrambles:** Generate high-quality scrambles for all official WCA puzzles (2x2 - 7x7, Megaminx, Pyraminx, etc.), plus the FTO.
- **Visual Representations:** `/scramble`, `/daily` and `/train` show a 2D image of the scrambled state to help you verify your scramble.
- **Personal Stopwatch:** Time your solves with an interactive stopwatch view.
- **Solve History:** Track your progress with a database-backed history system.
- **WCA Averages:** Automatically calculates **Average of 5 (Ao5)** and **Average of 12 (Ao12)** according to WCA standards (removing best/worst solves).
- **Per-Puzzle Tracking:** Keeps your history organized by puzzle type. Full solve history is retained; `/time` shows your 15 most recent solves.
- **Personal Bests:** See your best single, Ao5 and Ao12 for each puzzle.
- **3x3 Levels:** Your best Ao12 gives you a level, such as sub-30 or sub-20. See how far the next one is, and compare levels on the leaderboard.
- **Level Roles:** Server admins can give members a role for their 3x3 level. It changes by itself when a member gets faster.
- **Algorithm Library:** Access OLL and PLL algorithm guides with visual aids.
- **Algorithm Trainer:** Practice PLL, OLL and F2L cases with scrambles that lead to them.
- **Solver and Solution Checker:** Get a solution for a scramble, or check whether your own solution works.
- **Daily Competition:** Compete with friends in your server on a new scramble every day, with an optional daily reminder by DM.

---

## Commands

| Command | Description |
| :--- | :--- |
| `/scramble [puzzle]` | Generates a scramble for the specified puzzle, with its image and a timer. |
| `/sessions [puzzle] [count]` | Generates multiple scrambles of the same NxN puzzle (max count varies by size: 10 for 2x2–4x4, 7 for 5x5, 6 for 6x6, 5 for 7x7). |
| `/solve [puzzle] [scramble]` | Finds a solution for a scramble (2x2, 3x3, pyraminx or skewb). Only you see it. |
| `/check [puzzle] [scramble] [solution]` | Tells you whether your solution solves a scramble, for every puzzle. Only you see it. |
| `/stopwatch [puzzle]` | Launches an interactive timer to record a new solve. |
| `/time [puzzle]` | Displays your 15 most recent solves and current averages for a puzzle. |
| `/personal_bests [puzzle]` | Shows your best single, Ao5 and Ao12 for a puzzle, and your level for the 3x3. |
| `/adjust_time [timeid] [operation]` | Adds a +2 penalty to one of your solves, or marks it as DNF. `/time` shows the TimeID. |
| `/delete_time [timeid]` | Removes a specific solve from your history using its TimeID. |
| `/oll [group]` | View OLL algorithms with visual guides and pagination. |
| `/pll [group]` | View PLL algorithms with visual guides and pagination. |
| `/train [set] [case]` | Practice PLL, OLL or F2L cases with scrambles that lead to them. Without a case, you get random ones. |
| `/daily` | Shows today's daily scramble with a timer. Only you see it. |
| `/reminder set` | Turns on a daily reminder DM, at the time and timezone you choose. |
| `/reminder show` | Shows your current reminder settings. |
| `/reminder disable` | Turns off your daily reminder. |
| `/leaderboard` | Shows today's daily scramble ranking for the current server, with each member's 3x3 level. |
| `/level_roles on` | For server admins: creates a role for each 3x3 level, and gives members theirs as they solve. The bot needs the Manage Roles permission. |
| `/level_roles off` | For server admins: stops giving level roles and deletes them. |
| `/invite` | Generates invite link. |
| `/help` | Lists the available commands. |

---
