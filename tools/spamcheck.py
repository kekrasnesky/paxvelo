# Read-only look at who joined or signed up in the last two days, to see
# what a spam bot is putting in. Run on the server:
#   ssh root@SERVER python3 - < tools/spamcheck.py
import json
from datetime import datetime, timedelta, timezone

d = json.load(open("/opt/paxvelo/data/paxvelo.json"))
since = datetime.now(timezone.utc) - timedelta(days=2)
ips = {}
for w in d.get("waivers") or []:
    if w.get("ip"):
        ips.setdefault(w["member_id"], w["ip"])


def when(s):
    try:
        return datetime.fromisoformat(s.replace("Z", "+00:00"))
    except Exception:
        return datetime.min.replace(tzinfo=timezone.utc)


rows = [m for m in d.get("members") or [] if when(m.get("joined", "")) >= since]
rows.sort(key=lambda m: m.get("joined", ""))
print(len(rows), "new since", since.strftime("%Y-%m-%d %H:%M UTC"))
for m in rows:
    kind = "join" if (m.get("plan") or m.get("terms_agreed") or m.get("pending_join")) else "newsletter"
    print(" | ".join([
        m.get("joined", "")[:19], kind, m.get("plan", "-"),
        "unconfirmed" if m.get("unconfirmed") else "confirmed",
        repr(m.get("name", "")), m.get("email", ""),
        "phone" if m.get("phone") else "no phone",
        repr(m.get("level", "")), ips.get(m.get("id"), "-"),
    ]))
