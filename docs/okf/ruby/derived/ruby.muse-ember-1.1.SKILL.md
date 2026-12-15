---
name: ruby-tuning-muse-ember-1.1
description: >
  Corrective Ruby knowledge for muse-ember-1.1 on dynamic method dispatch: `method_missing` must fall through to `super` for names it does not handle.
when_to_use: >
  Load when the provider-stripped model id (see stack-detection.md) resolves to
  exactly `muse-ember-1.1` AND the repository is a Ruby project (`Gemfile`, a `*.gemspec`, or Ruby source files). For any other model
  or repository, do not load.
tuned_for: muse-ember-1.1
tuned_version: "1.1"
stack: ruby
source_scorecard: ../scores/muse-ember-1.1.md
threshold: 0.85
revalidate_when: model_version changes
---
# Ruby corrections for muse-ember-1.1

<!-- kaizen:digest -->
**Ruby `method_missing` — three parts, always all three:** handle the names you own; call `super` for every other name (so real `NoMethodError`s still surface); override `respond_to_missing?` with the same name test.
<!-- /kaizen:digest -->

## objects-methods: `method_missing` must call `super`

- Every override and every explanation of `method_missing` includes the `super`
  fallthrough. Without it, typos and genuinely missing methods are swallowed or
  return `nil` instead of raising `NoMethodError`.
- `respond_to_missing?` uses the same predicate and also falls through to
  `super`.

```ruby
def method_missing(name, *args, &block)
  return super unless name.start_with?("get_")
  @data[name.to_s.delete_prefix("get_")]
end

def respond_to_missing?(name, include_private = false)
  name.start_with?("get_") || super
end
```
