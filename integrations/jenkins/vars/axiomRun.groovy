// axiomRun: trigger one Axiom action, wait for it, and fail the build if it
// fails. See docs/jenkins-integration.md for the options.
//
// Needs an agent with sh and curl. Every value reaches the shell through the
// environment and is only ever expanded inside double quotes, so an action
// parameter cannot become shell code. The scripts start with their own #! line
// because Jenkins otherwise runs sh with -x, which prints expanded values.

import groovy.json.JsonOutput
import groovy.json.JsonSlurperClassic
import groovy.transform.Field

@Field static final List REQUIRED = ['url', 'action', 'caCredentialsId', 'certCredentialsId', 'keyCredentialsId']

@Field static final Map DEFAULTS = [
    parameters     : [:],
    idempotencyKey : '',
    timeoutSeconds : 900,
    pollSeconds    : 10,
    triggerAttempts: 5,
    showLogs       : false,
]

def call(Map args) {
    Map opts = checkedOptions(args)
    // Chosen once per call and reused by every retry below, so a trigger whose
    // response was lost returns the job it started instead of starting another.
    String key = opts.idempotencyKey ?: "jenkins-${UUID.randomUUID()}".toString()

    withCredentials([
        file(credentialsId: opts.caCredentialsId, variable: 'AXIOM_CA'),
        file(credentialsId: opts.certCredentialsId, variable: 'AXIOM_CERT'),
        file(credentialsId: opts.keyCredentialsId, variable: 'AXIOM_KEY'),
    ]) {
        String jobId = trigger(opts, key)
        echo "axiom: ${opts.action} started as job ${jobId}"

        Map job = waitForJob(opts, jobId)
        if (job.status != 'succeeded' || opts.showLogs) {
            printLogs(opts, jobId)
        }
        if (job.status != 'succeeded') {
            String exit = job.exit_code == null ? '' : ", exit code ${job.exit_code}"
            String reason = job.error ? ": ${job.error}" : ''
            error("axiom: ${opts.action} ${job.status} (job ${jobId}${exit})${reason}")
        }
        echo "axiom: ${opts.action} succeeded in ${job.duration_ms ?: 0} ms"
        return [jobId: jobId, status: job.status, exitCode: job.exit_code, durationMs: job.duration_ms ?: 0]
    }
}

Map checkedOptions(Map args) {
    Map given = args ?: [:]
    List unknown = given.keySet().findAll { !(it in REQUIRED) && !DEFAULTS.containsKey(it) } as List
    if (unknown) {
        error("axiomRun: unknown option(s): ${unknown.join(', ')}")
    }
    List missing = REQUIRED.findAll { !given[it] }
    if (missing) {
        error("axiomRun: missing option(s): ${missing.join(', ')}")
    }
    Map opts = DEFAULTS + given
    if (!opts.url.toString().startsWith('https://')) {
        error('axiomRun: url must start with https://')
    }
    // The action is part of the URL path, so it is held to the agent's own rule.
    if (!(opts.action.toString() ==~ /[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}/)) {
        error("axiomRun: invalid action name '${opts.action}'")
    }
    for (name in ['timeoutSeconds', 'pollSeconds', 'triggerAttempts']) {
        if (!(opts[name] instanceof Integer) || opts[name] < 1) {
            error("axiomRun: ${name} must be a whole number of at least 1")
        }
    }
    List empty = opts.parameters.findAll { it.value == null }.collect { it.key }
    if (empty) {
        error("axiomRun: parameter(s) without a value: ${empty.join(', ')}")
    }
    opts.url = opts.url.toString().replaceAll('/+$', '')
    return opts
}

String trigger(Map opts, String key) {
    // The agent accepts only string values.
    Map parameters = opts.parameters.collectEntries { [(it.key.toString()): it.value.toString()] }
    String body = JsonOutput.toJson([parameters: parameters])

    Map response = [:]
    for (int attempt = 1; attempt <= opts.triggerAttempts; attempt++) {
        if (attempt > 1) {
            sleep(time: opts.pollSeconds, unit: 'SECONDS')
        }
        response = request("${opts.url}/v1/actions/${opts.action}", body, key)
        if (response.status == 202) {
            return parse(response.body).job_id
        }
        if (!worthRetrying(response.status)) {
            break
        }
        echo "axiom: trigger attempt ${attempt} of ${opts.triggerAttempts}: ${describe(response)}"
    }
    error("axiom: could not trigger ${opts.action}: ${describe(response)}")
}

Map waitForJob(Map opts, String jobId) {
    long deadline = System.currentTimeMillis() + opts.timeoutSeconds * 1000L
    while (true) {
        Map response = request("${opts.url}/v1/jobs/${jobId}", '', '')
        if (response.status == 200) {
            Map job = parse(response.body)
            if (job.status in ['succeeded', 'failed', 'cancelled']) {
                return job
            }
        } else if (response.status == 404) {
            error("axiom: job ${jobId} is no longer known to the agent, so its result is unknown. " +
                  'The agent restarted without jobs.state_path, or the job aged out of its history; check its audit log.')
        } else if (worthRetrying(response.status)) {
            echo "axiom: polling job ${jobId}: ${describe(response)}"
        } else {
            error("axiom: could not read job ${jobId}: ${describe(response)}")
        }
        if (System.currentTimeMillis() >= deadline) {
            error("axiom: job ${jobId} did not finish within ${opts.timeoutSeconds} s. " +
                  'It may still be running: the agent stops it only at the action\'s own timeout.')
        }
        sleep(time: opts.pollSeconds, unit: 'SECONDS')
    }
}

void printLogs(Map opts, String jobId) {
    Map response = request("${opts.url}/v1/jobs/${jobId}/logs", '', '')
    if (response.status != 200) {
        echo "axiom: no output available for job ${jobId}: ${describe(response)}"
        return
    }
    Map logs = parse(response.body)
    echo "axiom: stdout of job ${jobId}${logs.stdout_truncated ? ' (truncated)' : ''}:\n${logs.stdout}"
    if (logs.stderr) {
        echo "axiom: stderr of job ${jobId}${logs.stderr_truncated ? ' (truncated)' : ''}:\n${logs.stderr}"
    }
}

// 0 is a connection that failed or broke off. The trigger is safe to repeat
// after any of these because it carries an idempotency key.
boolean worthRetrying(int status) {
    return status == 0 || status == 429 || status >= 500
}

// Sends a POST when body is not empty, otherwise a GET. withEnv unsets a variable
// that is given an empty value, so the script must expect both to be missing.
Map request(String url, String body, String key) {
    String output = ''
    withEnv(["AXIOM_REQUEST_URL=${url}", "AXIOM_REQUEST_BODY=${body}", "AXIOM_REQUEST_KEY=${key}"]) {
        output = sh(label: "axiom: ${body ? 'POST' : 'GET'} ${url}", returnStdout: true, script: '''#!/bin/sh
set -u
set -- -sS --connect-timeout 10 --max-time 60 \
  --cacert "$AXIOM_CA" --cert "$AXIOM_CERT" --key "$AXIOM_KEY" \
  -w '\\n%{http_code}' "$AXIOM_REQUEST_URL"
if [ -n "${AXIOM_REQUEST_BODY:-}" ]; then
  printf '%s' "$AXIOM_REQUEST_BODY" | curl "$@" -X POST --data-binary @- \
    -H 'Content-Type: application/json' -H "Idempotency-Key: $AXIOM_REQUEST_KEY" || printf '\\n000'
else
  curl "$@" || printf '\\n000'
fi
''')
    }
    // The last line is the status, so a transfer that broke off half way
    // counts as a failed connection whatever status it had started with.
    int split = output.lastIndexOf('\n')
    return [status: output.substring(split + 1).trim() as Integer, body: output.substring(0, split)]
}

String describe(Map response) {
    if (response.status == 0) {
        return 'connection failed (curl\'s message is above)'
    }
    return "HTTP ${response.status} ${response.body.trim()}"
}

@NonCPS
Map parse(String json) {
    return new JsonSlurperClassic().parseText(json) as Map
}
