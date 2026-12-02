## See topics and consumer lag

Open the app's overview page and the **Topics and consumer lag** panel shows each topic (partitions, copies, whether every copy is in sync) and each consumer group (members and how many messages it is behind). It is read-only: Levelrail runs `kafka-topics.sh --describe` and `kafka-consumer-groups.sh --describe --all-groups` inside a running broker, using the client settings file the broker wrote at start, so the admin password is never read or sent to your browser.

From a terminal, `levelrail-cli apps kafka <name>` prints the same topics and consumer groups (add `--json` for the raw view). The panel only appears for apps deployed from this template. Reading it needs the read ability on the app. How long each command may run (each of the two commands has its own limit), how much output is read, and how long a result is reused are runtime settings (`kafka.view_timeout`, `kafka.view_max_output_bytes` and `kafka.view_cache_seconds`), changed live in settings. If one command fails or times out, the other part of the view still shows.

The output parsers were checked against sample output only, not against every Kafka release or a live consumer workload. If a Kafka upgrade changes the tool output, a column can read as empty or a row can be skipped, and the panel shows what it could parse.
