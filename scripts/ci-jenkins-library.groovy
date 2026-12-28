// Run by scripts/ci-jenkins-library.sh as a Jenkins init script: configures the
// library and credentials, runs one pipeline per case, writes /work/out/result
// and stops Jenkins.
import com.cloudbees.plugins.credentials.CredentialsScope
import com.cloudbees.plugins.credentials.SecretBytes
import com.cloudbees.plugins.credentials.SystemCredentialsProvider
import hudson.console.ConsoleNote
import hudson.init.InitMilestone
import hudson.security.ACL
import jenkins.model.Jenkins
import jenkins.plugins.git.GitSCMSource
import org.jenkinsci.plugins.plaincredentials.impl.FileCredentialsImpl
import org.jenkinsci.plugins.workflow.cps.CpsFlowDefinition
import org.jenkinsci.plugins.workflow.job.WorkflowJob
import org.jenkinsci.plugins.workflow.libs.GlobalLibraries
import org.jenkinsci.plugins.workflow.libs.LibraryConfiguration
import org.jenkinsci.plugins.workflow.libs.SCMSourceRetriever

def out = new File('/work/out/result.tmp')

def configure = {
    def store = SystemCredentialsProvider.instance
    ['ca.crt', 'client.crt', 'client.key'].each { name ->
        store.credentials.add(new FileCredentialsImpl(CredentialsScope.GLOBAL, name, name, name,
            SecretBytes.fromBytes(new File("/work/certs/${name}").bytes)))
    }
    store.save()
    def retriever = new SCMSourceRetriever(new GitSCMSource('file:///tmp/library'))
    retriever.libraryPath = 'integrations/jenkins/'
    def library = new LibraryConfiguration('axiom', retriever)
    library.defaultVersion = 'main'
    GlobalLibraries.get().libraries = [library]
}

def call = { String options ->
    """@Library('axiom') _
node {
    def result = axiomRun(url: env.AXIOM_URL, caCredentialsId: 'ca.crt', certCredentialsId: 'client.crt',
        keyCredentialsId: 'client.key', pollSeconds: 1, ${options})
    echo "returned \${result.status} \${result.exitCode}"
}"""
}

def cases = [
    [name: 'success', script: call("action: 'ok'"), result: 'SUCCESS',
     has: ['returned succeeded 0'], lacks: ['output-of-ok']],
    [name: 'showLogs', script: call("action: 'ok', showLogs: true"), result: 'SUCCESS', has: ['output-of-ok']],
    [name: 'failure', script: call("action: 'fail'"), result: 'FAILURE',
     has: ['why-it-failed', 'exit code 7'], lacks: ['returned']],
    [name: 'parameter is data, not shell',
     script: call('''action: 'echo', showLogs: true, parameters: [value: 'a"b $(touch /tmp/pwned) `id`']'''),
     result: 'SUCCESS', has: ['[a"b $(touch /tmp/pwned) `id`]']],
    [name: 'parameter value is not logged', script: call("action: 'echo', parameters: [value: 'not-in-the-log']"),
     result: 'SUCCESS', lacks: ['not-in-the-log']],
    [name: 'not allowed', script: call("action: 'other'"), result: 'FAILURE', has: ['HTTP 403'], lacks: ['attempt']],
    [name: 'agent unreachable', script: call("action: 'ok', triggerAttempts: 2").replace('env.AXIOM_URL', "'https://127.0.0.1:1'"),
     result: 'FAILURE', has: ['attempt 2 of 2', 'connection failed']],
    [name: 'bad option', script: call("action: 'ok', timeout: 5"), result: 'FAILURE', has: ['unknown option(s): timeout']],
    [name: 'key, first use', script: call("action: 'count', idempotencyKey: 'build-1'"), result: 'SUCCESS'],
    [name: 'key, second use', script: call("action: 'count', idempotencyKey: 'build-1'"), result: 'SUCCESS'],
    [name: 'no key', script: call("action: 'count'"), result: 'SUCCESS'],
]

Thread.start {
    int failed = 0
    try {
        while (Jenkins.get().initLevel != InitMilestone.COMPLETED) {
            Thread.sleep(500)
        }
        def context = ACL.as2(ACL.SYSTEM2)
        try {
            configure()
            cases.eachWithIndex { c, i ->
                def job = Jenkins.get().createProject(WorkflowJob, "case-${i}")
                job.definition = new CpsFlowDefinition(c.script, true)
                def run = job.scheduleBuild2(0).get()
                def log = ConsoleNote.removeNotes(run.log)
                def problems = []
                if (run.result.toString() != c.result) { problems << "result ${run.result}, want ${c.result}" }
                (c.has ?: []).each { if (!log.contains(it)) { problems << "log lacks '${it}'" } }
                (c.lacks ?: []).each { if (log.contains(it)) { problems << "log contains '${it}'" } }
                out << (problems ? "FAIL ${c.name}: ${problems.join('; ')}\n${log}\n" : "ok   ${c.name}\n")
                failed += problems ? 1 : 0
            }
            if (new File('/tmp/pwned').exists()) {
                out << 'FAIL a parameter was executed by the shell\n'
                failed++
            }
        } finally {
            context.close()
        }
        out << "Jenkins ${Jenkins.version}\n"
    } catch (Throwable t) {
        out << "FAIL ${t}\n${t.stackTrace.take(20).join('\n')}\n"
        failed++
    }
    out << (failed ? "${failed} FAILED\n" : 'ALL PASSED\n')
    out.renameTo('/work/out/result')
    Runtime.runtime.halt(0)
}
