#!/usr/bin/env bash
# Deploys everything (US-14): the API, the table and the hosting with SAM, then
# the frontend files to the bucket, then a CloudFront invalidation.
#
#   scripts/deploy.sh [stack-name]      default: $STACK_NAME or recovery-quiz
#
# US-21: CloudFront proves itself to the API with a random value (the
# OriginSecret parameter). It is generated here on the first deploy, never
# stored in the repository or printed, and kept by later deploys (sam deploy
# reuses a parameter's previous value when none is given). ROTATE_ORIGIN_SECRET=1
# makes a new one; the API then refuses requests for the few minutes CloudFront
# takes to pick it up. WEB_ACL_ARN=<arn> attaches an AWS WAF web ACL made by
# scripts/deploy-waf.sh; WEB_ACL_ARN= (empty) detaches it.
#
# Credentials and Region come from your AWS CLI profile (AWS_PROFILE,
# AWS_REGION); nothing account-specific is stored in the repo. Needs the SAM
# CLI, the AWS CLI and Go.
set -euo pipefail
cd "$(dirname "$0")/.."

stack="${1:-${STACK_NAME:-recovery-quiz}}"

# On Windows (Git Bash) the SAM CLI is sam.cmd.
if ! command -v sam >/dev/null && command -v sam.cmd >/dev/null; then
  sam() { sam.cmd "$@"; }
fi

overrides=()
has_secret="$(aws cloudformation describe-stacks --stack-name "$stack" \
  --query "length(Stacks[0].Parameters[?ParameterKey=='OriginSecret'])" --output text 2>/dev/null || true)"
if [ "$has_secret" != 1 ] || [ "${ROTATE_ORIGIN_SECRET:-}" = 1 ]; then
  secret="$(od -An -tx1 -N32 /dev/urandom | tr -d ' \n')"
  overrides+=("OriginSecret=$secret")
fi
if [ -n "${WEB_ACL_ARN+set}" ]; then
  overrides+=("WebAclArn=$WEB_ACL_ARN")
fi

sam build
sam deploy \
  --stack-name "$stack" \
  --resolve-s3 \
  --capabilities CAPABILITY_IAM \
  --no-confirm-changeset \
  --no-fail-on-empty-changeset \
  ${overrides[@]+--parameter-overrides "${overrides[@]}"}

output() {
  aws cloudformation describe-stacks --stack-name "$stack" \
    --query "Stacks[0].Outputs[?OutputKey=='$1'].OutputValue" --output text
}
bucket="$(output WebBucketName)"
distribution="$(output DistributionId)"
url="$(output SiteUrl)"
api="$(output ApiUrl)"

# no-cache: browsers revalidate, so a new deploy shows up at once.
aws s3 sync web/ "s3://$bucket" --delete --cache-control no-cache
aws cloudfront create-invalidation --distribution-id "$distribution" --paths '/*' >/dev/null

echo "Deployed $stack: $url"
echo "Check it: scripts/smoke.sh $url $api"
