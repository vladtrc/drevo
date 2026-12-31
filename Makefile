.DEFAULT_GOAL := help

ifneq ($(filter find show import,$(firstword $(MAKECMDGOALS))),)
export FAMILY_ARGS := $(wordlist 2,$(words $(MAKECMDGOALS)),$(MAKECMDGOALS))
.PHONY: $(firstword $(MAKECMDGOALS))
$(firstword $(MAKECMDGOALS)):
	@python3 family $@ $$FAMILY_ARGS
%:
	@:
else
.PHONY: help init check build build-public stats zip hooks test
help:
	@python3 family --help
	@echo ''
	@echo 'Примеры: make init | make check | make build | make build-public | make find Соколов | make import tree.ged'

init check build stats zip:
	@python3 family $@

build-public:
	@python3 family build --public

hooks:
	@git config --local core.hooksPath .githooks
	@chmod +x .githooks/pre-commit

test:
	@python3 -m unittest discover -s tests
endif
