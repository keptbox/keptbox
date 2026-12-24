# ADR 0082: What is looked for in one's own photos

Status: accepted · 2026-12-23. Adds to ADR 0039 (faces) and ADR 0071 (text in photos).

## Context

Whether faces are looked for and text is read was the administrator's choice alone, for everyone on the server. What that costs is the
administrator's business: memory, processor time, models to fetch. What is looked for in somebody's photos is that person's.

## Decision

**Two switches of one's own**, in the settings under Photos, on the web and in the app: *People in photos* and *Text in photos*. It happens when the
administrator has it on for the server and the owner of the photo has not turned it off. Both start on, so a server goes on as before. Where the
administrator has not turned one on, its switch says so, and still keeps the choice for the day that changes.

**The owner of the photo decides**, also for a photo others see in a shared folder or an album.

**Off deletes what was found**, after a question that says so: the text, or the faces, the people made of them and the names given to them. A
switch that only hid them would leave the data of someone who just said no. The photos stay. This differs from the administrator's switches, which keep what
was found: those are about the machine. Turned on again, the photos are read again. Names that came with an import (ADR 0057) are part of what was
brought in, stay, and are used again.

**A photo being looked into at that moment** is not kept either: the choice is asked again in the change that would keep it.

The administrator's counts leave out the photos of those who said no, so that they reach their end. The administrator is not shown who chose what.

## Checked

On SQLite and PostgreSQL: what is deleted and what is not, for the one who chose and for another person, documents' text included; the choice made while a photo
was being read; reading again. The two screens, with a server that refuses.

## Known limits

- A database backup made before still holds what was found, until it is replaced by a newer one.
