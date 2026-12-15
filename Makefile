# make deploy STAGE=preview CONTACT_URL=https://...
# Needs the SAM CLI and AWS credentials. See deploy/template.yaml for the first deploy.
REGION ?= us-east-2
# Where SAM uploads the code: S3_BUCKET, or a bucket that SAM creates.
UPLOAD = $(if $(S3_BUCKET),--s3-bucket $(S3_BUCKET) --s3-prefix aqv,--resolve-s3)
GOBUILD = CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -tags lambda.norpc -ldflags "-s -w"

.PHONY: build deploy

build:
	$(GOBUILD) -o deploy/build/api/bootstrap ./cmd/app
	$(GOBUILD) -o deploy/build/jobs/bootstrap ./cmd/jobs

deploy: build
	@test -n "$(STAGE)" || { echo "STAGE is required: preview or prod"; exit 1; }
	@test -n "$(CONTACT_URL)" || { echo "CONTACT_URL is required"; exit 1; }
	sam deploy --template-file deploy/template.yaml --stack-name aqv-$(STAGE) --region $(REGION) \
		$(UPLOAD) --capabilities CAPABILITY_IAM --no-fail-on-empty-changeset \
		--parameter-overrides Stage=$(STAGE) ScraperContactUrl=$(CONTACT_URL)
