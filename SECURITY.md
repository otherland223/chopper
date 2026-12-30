# Security

Please report a problem through "Report a vulnerability" on the Security page of this repository, not in a public issue. Only the newest version gets repairs.

Chopper is built for one person on their own computer. It reads the sessions of that person, which can have secrets in them. The view runs only at `127.0.0.1`, and gives session data only with the key from the printed address. Chopper never changes or deletes a session file, it only adds copies, readable by their owner alone. "Group by topic" sends the beginning of prompts and answers to Claude.
