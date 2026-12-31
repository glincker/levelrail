// Runs inside the app's own image with the app's installed bullmq. Prints counts and codes only.
const [mode, prefix, queueName, jobId, cap, urlVar, hostVar, portVar, userVar, passVar] = process.argv.slice(1);

function done(result, retried = 0, errors = 0, remaining = null) {
  process.stdout.write('LR_QUEUE_RETRY ' + JSON.stringify({ result, retried, errors, remaining }) + '\n', () => {
    process.exit(result === 'done' && errors === 0 ? 0 : result === 'nothing_failed' ? 0 : 3);
  });
}

function connection() {
  const c = { maxRetriesPerRequest: 1, connectTimeout: 10000, retryStrategy: () => null };
  const env = (name) => (name ? process.env[name] : undefined);
  // A managed database's certificate is self signed for its container name, so trust and check exactly that.
  const ca = process.env.LR_QUEUE_CA;
  const tls = ca ? { ca, servername: process.env.LR_QUEUE_TLS_NAME } : {};
  if (env(urlVar)) {
    const u = new URL(env(urlVar));
    c.host = u.hostname.replace(/^\[|\]$/g, '');
    c.port = Number(u.port || 6379);
    if (u.username) c.username = decodeURIComponent(u.username);
    if (u.password) c.password = decodeURIComponent(u.password);
    if (u.protocol === 'rediss:') c.tls = tls;
    return c;
  }
  c.host = env(hostVar);
  c.port = Number(env(portVar) || 6379);
  if (env(userVar)) c.username = env(userVar);
  if (env(passVar)) c.password = env(passVar);
  if (ca) c.tls = tls;
  return c;
}

async function main() {
  let Queue;
  try {
    ({ Queue } = require('bullmq'));
  } catch (e) {
    return done('library_missing');
  }
  const queue = new Queue(queueName, { prefix, connection: connection() });
  queue.on('error', () => {});
  try {
    await queue.waitUntilReady();
  } catch (e) {
    return done('connect_failed');
  }
  let retried = 0;
  let errors = 0;
  if (mode === 'one') {
    const job = await queue.getJob(jobId);
    if (!job) return done('job_not_found');
    if ((await job.getState()) !== 'failed') return done('job_not_failed');
    await job.retry('failed');
    retried = 1;
  } else {
    const jobs = await queue.getFailed(0, Number(cap) - 1);
    if (jobs.length === 0) return done('nothing_failed', 0, 0, 0);
    for (const job of jobs) {
      try {
        await job.retry('failed');
        retried++;
      } catch (e) {
        errors++;
      }
    }
  }
  const remaining = await queue.getFailedCount();
  await queue.close();
  done('done', retried, errors, remaining);
}

main().catch(() => done('failed'));
