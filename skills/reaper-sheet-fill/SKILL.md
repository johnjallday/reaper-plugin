---
name: reaper-sheet-fill
description: Run one fill of a Music Production Home's sheet with the single tool Ori gives the REAPER Assistant, retry rows that failed, and stop. Use only when Ori starts a fill and offers fill_rows; it is not a way to read a project.
---

# Filling a Home's sheet (one tool, then stop)

A Music Production Home keeps a sheet of its songs. When the Home's owner or its
Portfolio Manager asks, Ori starts one run and gives you one tool, `fill_rows`.
Ori chooses the files, asks this plugin to read them, checks every value and
saves it. You decide only the order of work and what to try again.

1. **Call `fill_rows` with no argument first.** Ori fills every row that needs
   it, in batches, and answers with counts and at most 20 `failed_rows`, each a
   row ID and a reason.
2. **Look only at rows whose reason is `failed`.** Their file could not be read
   this time, often because one other file in the same batch stopped the read.
   Call `fill_rows` with `{"row": "<that ID>"}` to try it by itself.
3. **Try a row at most twice by itself.** If it failed both times, leave it: the
   receipt keeps it, and the owner can ask again later.
4. **Leave the other reasons alone.** `too_large`, `unreadable` and `changed` do
   not get better by trying again: the file is over the size limit, is not a
   project REAPER saved, or changed while it was being read.
5. **Stop when nothing is left to try.** If the answer says the run stopped, stop
   too.

You never need a file's name, path or contents to do this, and you are given
none. Do not ask for them, do not guess a row ID, and do not read a project any
other way: no shell, no Web Remote, no other tool. You write no value yourself.
A row that could not be read stays empty, which is right: never fill a gap with
a guess.
