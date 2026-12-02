## See topics and consumer lag

Open the app's overview page and the **Topics and consumer lag** panel shows each topic (partitions, copies, whether every copy is in sync) and each consumer group (members and how many messages it is behind). It is read-only: Levelrail runs `kafka-topics.sh --describe` and `kafka-consumer-groups.sh --describe --all-groups` inside a running broker, using the client settings file the broker wrote at start, so the admin password is never read or sent to your browser.

The panel only appears for apps deployed from this template. Reading it needs the read ability on the app. How long each command may run and how much output is read are runtime settings (`kafka.view_timeout` and `kafka.view_max_output_bytes`), changed live in settings.

The output parsers were checked against sample output only, not against every Kafka release or a live consumer workload. If a Kafka upgrade changes the tool output, a column can read as empty or a row can be skipped, and the panel shows what it could parse.
