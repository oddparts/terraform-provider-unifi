TEST         ?= ./unifi
TESTARGS     ?=
TEST_COUNT   ?= 1
TEST_TIMEOUT ?= 10m

.PHONY: default
default: build

.PHONY: build
build:
	go install

.PHONY: validate-examples
validate-examples:
	go run ./cmd/validate-examples

.PHONY: testacc
testacc:
	@run_flag=$$TEST_RUN; \
	if [ -z "$$run_flag" ]; then \
		case " $(TESTARGS) " in \
			*" -run "*|*" -run="*) ;; \
			*) run_flag='^TestAcc' ;; \
		esac; \
	fi; \
	TF_ACC=1 go tool gotestsum --junitfile junit.xml -- -tags acceptance -coverprofile=coverage.txt -covermode=atomic -count $(TEST_COUNT) -timeout $(TEST_TIMEOUT) $(TEST) $(TESTARGS) $${run_flag:+-run "$$run_flag"}
