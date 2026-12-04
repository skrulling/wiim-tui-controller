# linkplay_client.pem

LinkPlay's shared client certificate and key. Speakers on newer LinkPlay
firmware (for example Audio Pro's second generation, "MkII") only answer the
HTTP API on port 4443 to clients that present it.

It is the same self-signed certificate every LinkPlay app ships with (valid
until 2046), not tied to any user or speaker. This copy comes from
[ramikg/linkplay-cli](https://github.com/ramikg/linkplay-cli)
(`linkplay_cli/certs/linkplay_client.pem`, Unlicense); the same file is used by
python-linkplay (Home Assistant's LinkPlay integration), pywiim and others.

SHA-256 fingerprint:
`C7:2B:BC:07:6D:AD:BB:F9:9B:62:84:6A:DD:1E:9D:0E:15:95:43:A7:82:27:00:30:01:F9:62:1C:01:BB:CF:93`
