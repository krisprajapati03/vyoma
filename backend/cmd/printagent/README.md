# POS print agent

A very small program for the counter computer. The POS (in the browser) sends it the bill / KOT and it prints
on the thermal printer **without the print dialog**. Only the Go standard library, nothing to install.

It listens only on `127.0.0.1:9101` (this computer), so nobody on the network can use it.

## Build the .exe (once)

```
cd backend
go build -ldflags "-H=windowsgui" -o printagent.exe ./cmd/printagent
```

(Leave out `-H=windowsgui` if you want a console window that shows messages.) Copy `printagent.exe` to the counter PC,
for example `C:\POS\printagent.exe`. On Linux/Mac use plain `go build ./cmd/printagent` (network printers only).

## Run it

Double click `printagent.exe`. Check in a browser: http://127.0.0.1:9101/status should show `{"ok":true,...}`.
Another port: `printagent.exe -addr 127.0.0.1:9200` or set `PRINT_AGENT_ADDR`.

## Start with Windows

Easy way: press `Win+R`, type `shell:startup`, put a shortcut of `printagent.exe` in that folder.

Or with one command (Command Prompt):

```
schtasks /create /tn "POS Print Agent" /tr "C:\POS\printagent.exe" /sc onlogon /rl limited
```

## Connect the POS

1. In the POS open Print settings, agent address `http://127.0.0.1:9101`.
2. Press "Find printers" and choose the bill printer and the kitchen printer. A USB printer shows up by its Windows
   name (install the printer in Windows first; the agent sends raw ESC/POS, the driver does not change the layout).
   A LAN printer: type `tcp://192.168.1.50:9100` (its IP address; 9100 is the usual port).
3. Switch on auto print for KOT / bill if you want printing without pressing Print.

## API

| call | what |
|---|---|
| `GET /status` | `{ok, version, os}` |
| `GET /printers` | `{printers: ["EPSON TM-T82", ...]}` (Windows only; empty on other systems) |
| `POST /print` | `{printer, data, copies}`: `printer` = Windows printer name or `tcp://ip:9100`, `data` = base64 ESC/POS bytes (max 512 KB), `copies` 1 to 5 |

Errors come as `{error: "plain English message"}`.

Allowed web pages: any `https://` site and `http://localhost`. A POS on plain http on another computer is refused.
