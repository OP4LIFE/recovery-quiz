# Recovery Quiz — MVP Overview

Source: *Naloga za kandidate: Recovery kviz* (PDF, Dec 17, 2026).

## Goal

A web quiz about training and recovery. In **2–3 minutes** it gives the user a **personal analysis**: an overall score, a score for each area, and 2–3 suggestions, each with the answers that led to it.
Backend in **Go**, running **serverless on AWS**.

## Documents

| File | What it contains |
|---|---|
| [../README.md](../README.md) | How to run and deploy it, the architecture, key decisions, unfinished parts |
| [user-stories.md](user-stories.md) | All user stories with acceptance criteria and priority |
| [mvp-plan.md](mvp-plan.md) | MVP scope, architecture, API, build order, definition of done |
| [post-mvp-plan.md](post-mvp-plan.md) | The Later stories (US-18..US-21): build order and design decisions |

## MVP in one table

| Area | In MVP | Later |
|---|---|---|
| Quiz flow | 8–12 questions on sleep, training, wellbeing and stress, with at least one branching question | Game-style format, going back to earlier questions |
| Results | Score 0–100, scores per area, 2–3 suggestions, each with "because you answered…" | Sharing results, history |
| Safety & privacy | Medical disclaimer, no personal data, general habits only | — |
| Robustness | Survives a page refresh, a double-submitted answer and invalid input | Rate limiting / WAF |
| Backend | Go on AWS Lambda + API Gateway (HTTP API); DynamoDB | — |
| Infra | IaC with AWS SAM | CI/CD pipeline |
| Tests | Scoring + branching unit tests | Frontend / E2E tests |
| Frontend | Simple, mobile-friendly static page | i18n (SL/EN), animations |
| Deliverables | Git repo (no keys), live link or video, README | — |

## Personas

| Persona | Need |
|---|---|
| **Quiz taker** (a recreational athlete) | Wants a quick, honest look at their recovery habits, without signing up |
| **Reviewer** (evaluates the assignment) | Wants to run it, understand the decisions and check the requirements are met |
| **Developer** (you) | Needs deterministic, testable logic and a repeatable deployment |
