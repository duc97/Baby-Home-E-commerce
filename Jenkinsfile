// CI for the whole repo (B9.4), for a multibranch job. Not in use yet: images are built by hand with
// infra/scripts/build-images.sh. Every stage calls a script that also works by hand.
// The agent (label `builder`) needs Docker (testcontainers, sqlc, image builds), Go, Node 22 with corepack/pnpm and
// bazelisk on PATH; its Bazel and pnpm caches stay between builds (nothing here wipes the workspace).
// Pushing needs NHABE_REGISTRY (host:port/ns) on the agent and a username/password credential `nhabe-registry`.
pipeline {
  agent { label 'builder' }
  options {
    timeout(time: 60, unit: 'MINUTES')
    buildDiscarder(logRotator(numToKeepStr: '30'))
    disableConcurrentBuilds(abortPrevious: true)
  }
  environment {
    NEXT_TELEMETRY_DISABLED = '1'
    // Protos must stay compatible with what the target branch (or, on main, the previous commit) already serves.
    PROTO_BASE = "${env.CHANGE_TARGET ? 'origin/' + env.CHANGE_TARGET : 'HEAD~1'}"
  }
  stages {
    stage('Checks') {
      parallel {
        stage('gazelle') { steps { sh 'bazelisk run //:gazelle -- -mode=diff' } }
        stage('buf') {
          steps {
            sh '''
              backend/scripts/buf.sh lint
              backend/scripts/buf.sh breaking --against "../../../.git#subdir=backend/libs/proto,ref=$PROTO_BASE"
            '''
          }
        }
        stage('golangci-lint') { steps { sh 'backend/scripts/lint.sh' } }
        stage('sqlc') {
          steps {
            sh 'for f in backend/services/*/sqlc.yaml; do s=${f#backend/services/}; backend/scripts/sqlc.sh "${s%/sqlc.yaml}" diff; done'
          }
        }
      }
    }
    stage('Tests') {
      parallel {
        stage('backend') { steps { sh 'bazelisk test //backend/...' } }
        stage('storefront') {
          steps {
            sh '''
              (cd packages/api-client && pnpm install --frozen-lockfile)
              cd apps/storefront
              pnpm install --frozen-lockfile
              pnpm exec next typegen
              pnpm lint
              pnpm exec tsc --noEmit
              pnpm test
            '''
          }
        }
        stage('admin') {
          steps {
            sh '''
              cd apps/admin
              pnpm install --frozen-lockfile
              pnpm exec next typegen
              pnpm lint
              pnpm exec tsc --noEmit
              pnpm test
            '''
          }
        }
      }
    }
    stage('Images') {
      when { anyOf { branch 'main'; buildingTag() } }
      steps {
        script {
          def tag = sh(returnStdout: true, script: 'git rev-parse --short=12 HEAD').trim()
          if (env.NHABE_REGISTRY) {
            withCredentials([usernamePassword(credentialsId: 'nhabe-registry', usernameVariable: 'REG_USER', passwordVariable: 'REG_PASS')]) {
              sh 'echo "$REG_PASS" | docker login -u "$REG_USER" --password-stdin "${NHABE_REGISTRY%%/*}"'
              sh "NHABE_TAG=${tag} REGISTRY=\$NHABE_REGISTRY infra/scripts/build-images.sh"
            }
          } else {
            sh "NHABE_TAG=${tag} infra/scripts/build-images.sh"
          }
        }
      }
    }
  }
}
