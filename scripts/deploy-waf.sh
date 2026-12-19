#!/usr/bin/env bash
# Deploys the optional per-client rate limit (US-21): waf.yaml, an AWS WAF web
# ACL for CloudFront, which AWS requires in us-east-1. It bills monthly, unlike
# the main stack, so deploy it only if the throttles in template.yaml are not
# enough. Then attach it to the site:
#
#   scripts/deploy-waf.sh [stack-name]      default: $WAF_STACK_NAME or recovery-quiz-waf
#   WEB_ACL_ARN=<printed ARN> scripts/deploy.sh
#
# To remove it: WEB_ACL_ARN= scripts/deploy.sh, then
# aws cloudformation delete-stack --region us-east-1 --stack-name recovery-quiz-waf
set -euo pipefail
cd "$(dirname "$0")/.."

stack="${1:-${WAF_STACK_NAME:-recovery-quiz-waf}}"
region=us-east-1

aws cloudformation deploy \
  --region "$region" \
  --stack-name "$stack" \
  --template-file waf.yaml \
  --no-fail-on-empty-changeset

arn="$(aws cloudformation describe-stacks --region "$region" --stack-name "$stack" \
  --query "Stacks[0].Outputs[?OutputKey=='WebAclArn'].OutputValue" --output text)"
echo "Deployed $stack: $arn"
echo "Attach it: WEB_ACL_ARN=$arn scripts/deploy.sh"
