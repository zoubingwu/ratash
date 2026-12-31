# Print an optspec for argparse to handle cmd's options that are independent of any subcommand.
function __fish_ratash_global_optspecs
    string join \n h/help V/version
end

function __fish_ratash_needs_command
    # Figure out if the current invocation already has a command.
    set -l cmd (commandline -opc)
    set -e cmd[1]
    argparse -s (__fish_ratash_global_optspecs) -- $cmd 2>/dev/null
    or return
    if set -q argv[1]
        # Also print the command, so this can be used to figure out what it is.
        echo $argv[1]
        return 1
    end
    return 0
end

function __fish_ratash_using_subcommand
    set -l cmd (__fish_ratash_needs_command)
    test -z "$cmd"
    and return 1
    contains -- $cmd[1] $argv
end

complete -c ratash -n "__fish_ratash_needs_command" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_needs_command" -s V -l version -d 'Print version'
complete -c ratash -n "__fish_ratash_needs_command" -f -a "start" -d 'Start the background Supervisor and wait until it is ready'
complete -c ratash -n "__fish_ratash_needs_command" -f -a "stop" -d 'Stop the Supervisor and its Managed Core'
complete -c ratash -n "__fish_ratash_needs_command" -f -a "restart" -d 'Restart the Supervisor and restore its committed runtime'
complete -c ratash -n "__fish_ratash_needs_command" -f -a "status" -d 'Print one status snapshot'
complete -c ratash -n "__fish_ratash_needs_command" -f -a "profile" -d 'Manage subscriptions and choose a base'
complete -c ratash -n "__fish_ratash_needs_command" -f -a "proxy" -d 'List Proxy Groups and select Nodes'
complete -c ratash -n "__fish_ratash_needs_command" -f -a "latency" -d 'Inspect latency across all Profiles'
complete -c ratash -n "__fish_ratash_needs_command" -f -a "rule" -d 'List and atomically mutate the Local Rule Set'
complete -c ratash -n "__fish_ratash_needs_command" -f -a "logs" -d 'Read recent, live or archived logs'
complete -c ratash -n "__fish_ratash_needs_command" -f -a "help" -d 'Show command help or the AI Agent operation contract'
complete -c ratash -n "__fish_ratash_using_subcommand start" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand start" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand stop" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand stop" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand restart" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand restart" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand status" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand status" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand profile; and not __fish_seen_subcommand_from add list use refresh remove" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand profile; and not __fish_seen_subcommand_from add list use refresh remove" -f -a "add" -d 'Preview an HTTP(S) subscription from --stdin or a URL'
complete -c ratash -n "__fish_ratash_using_subcommand profile; and not __fish_seen_subcommand_from add list use refresh remove" -f -a "list" -d 'List saved Profiles and their refresh state'
complete -c ratash -n "__fish_ratash_using_subcommand profile; and not __fish_seen_subcommand_from add list use refresh remove" -f -a "use" -d 'Preview a new base for settings and rules'
complete -c ratash -n "__fish_ratash_using_subcommand profile; and not __fish_seen_subcommand_from add list use refresh remove" -f -a "remove" -d 'Preview removal of a non-base Profile'
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from add" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from add" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from list" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from list" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from use" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from use" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from remove" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from remove" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand proxy; and not __fish_seen_subcommand_from groups list select" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand proxy; and not __fish_seen_subcommand_from groups list select" -f -a "list" -d 'List the Nodes exposed by one Proxy Group'
complete -c ratash -n "__fish_ratash_using_subcommand proxy; and not __fish_seen_subcommand_from groups list select" -f -a "select" -d 'Preview a Node selection in a Proxy Group'
complete -c ratash -n "__fish_ratash_using_subcommand proxy; and __fish_seen_subcommand_from list" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand proxy; and __fish_seen_subcommand_from list" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand proxy; and __fish_seen_subcommand_from select" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand proxy; and __fish_seen_subcommand_from select" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand latency; and not __fish_seen_subcommand_from list probe show" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand latency; and not __fish_seen_subcommand_from list probe show" -f -a "list" -d 'List latency samples for all Nodes'
complete -c ratash -n "__fish_ratash_using_subcommand latency; and not __fish_seen_subcommand_from list probe show" -f -a "show" -d 'Show the latency sample for one Node'
complete -c ratash -n "__fish_ratash_using_subcommand latency; and __fish_seen_subcommand_from list" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand latency; and __fish_seen_subcommand_from list" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand latency; and __fish_seen_subcommand_from show" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand latency; and __fish_seen_subcommand_from show" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand rule; and not __fish_seen_subcommand_from list add replace remove" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand rule; and not __fish_seen_subcommand_from list add replace remove" -f -a "list" -d 'List Local Rule Set entries in effective order'
complete -c ratash -n "__fish_ratash_using_subcommand rule; and not __fish_seen_subcommand_from list add replace remove" -f -a "add" -d 'Preview inserting a Rule String at an explicit position'
complete -c ratash -n "__fish_ratash_using_subcommand rule; and not __fish_seen_subcommand_from list add replace remove" -f -a "replace" -d 'Preview replacing one exact, complete Rule String'
complete -c ratash -n "__fish_ratash_using_subcommand rule; and not __fish_seen_subcommand_from list add replace remove" -f -a "remove" -d 'Preview removing one exact, complete Rule String'
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from list" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from list" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from add" -l before -d 'Insert before this exact, complete Rule String' -r
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from add" -l after -d 'Insert after this exact, complete Rule String' -r
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from add" -l prepend -d 'Insert before every existing rule'
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from add" -l append -d 'Insert after every existing rule'
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from add" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from add" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from replace" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from replace" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from remove" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from remove" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand logs; and not __fish_seen_subcommand_from stats status clear config" -l follow -d 'Continue streaming until interrupted'
complete -c ratash -n "__fish_ratash_using_subcommand logs" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand logs" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand help" -s h -l help -d 'Print help (see more with \'--help\')'
complete -c ratash -n "__fish_ratash_using_subcommand help" -f -a "agent" -d "Stable operation guidance for AI Agents and scripts"
complete -c ratash -n "__fish_ratash_needs_command" -f -a "apply" -d 'Commit one reviewed change using its single-use preflight ID'
complete -c ratash -n "__fish_ratash_using_subcommand apply" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand apply" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from add" -l dry-run -d 'Validate without issuing an apply ID'
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from add" -l expected-generation -d 'Reject a different Runtime Generation' -r
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from replace" -l dry-run -d 'Validate without issuing an apply ID'
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from replace" -l expected-generation -d 'Reject a different Runtime Generation' -r
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from remove" -l dry-run -d 'Validate without issuing an apply ID'
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from remove" -l expected-generation -d 'Reject a different Runtime Generation' -r
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from add" -l dry-run -d 'Validate without issuing an apply ID'
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from add" -l expected-generation -d 'Reject a different Runtime Generation' -r
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from use" -l dry-run -d 'Validate without issuing an apply ID'
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from use" -l expected-generation -d 'Reject a different Runtime Generation' -r
complete -c ratash -n "__fish_ratash_using_subcommand profile; and not __fish_seen_subcommand_from add list use refresh remove" -f -a "refresh" -d 'Preview a freshly downloaded Profile Snapshot'
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from refresh" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from refresh" -l dry-run -d 'Validate without issuing an apply ID'
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from refresh" -l expected-generation -d 'Reject a different Runtime Generation' -r
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from refresh" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand proxy; and __fish_seen_subcommand_from select" -l dry-run -d 'Validate without issuing an apply ID'
complete -c ratash -n "__fish_ratash_using_subcommand proxy; and __fish_seen_subcommand_from select" -l expected-generation -d 'Reject a different Runtime Generation' -r
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from add" -l check-host -d 'Require a successful HTTPS check for this host on preview and apply' -r
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from use" -l check-host -d 'Require a successful HTTPS check for this host on preview and apply' -r
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from refresh" -l check-host -d 'Require a successful HTTPS check for this host on preview and apply' -r
complete -c ratash -n "__fish_ratash_using_subcommand proxy; and __fish_seen_subcommand_from select" -l check-host -d 'Require a successful HTTPS check for this host on preview and apply' -r
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from add" -l check-host -d 'Require a successful HTTPS check for this host on preview and apply' -r
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from replace" -l check-host -d 'Require a successful HTTPS check for this host on preview and apply' -r
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from remove" -l check-host -d 'Require a successful HTTPS check for this host on preview and apply' -r
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from add" -l stdin -d 'Read a single Subscription URL from standard input instead of an argument'
complete -c ratash -n "__fish_ratash_needs_command" -f -a "connections" -d 'Inspect active connections'
complete -c ratash -n "__fish_ratash_using_subcommand connections; and not __fish_seen_subcommand_from list" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand connections; and not __fish_seen_subcommand_from list" -f -a "list" -d 'List a bounded snapshot of active connections'
complete -c ratash -n "__fish_ratash_using_subcommand connections; and __fish_seen_subcommand_from list" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand connections; and __fish_seen_subcommand_from list" -l host -d 'Match a destination IP, host, sniffed name or Tailscale name exactly' -r
complete -c ratash -n "__fish_ratash_using_subcommand connections; and __fish_seen_subcommand_from list" -l limit -d 'Limit the number of records' -r
complete -c ratash -n "__fish_ratash_using_subcommand connections; and __fish_seen_subcommand_from list" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand logs; and not __fish_seen_subcommand_from stats status clear config" -l tail -d 'Return the latest 1 to 256 matching records (default 50)' -r
complete -c ratash -n "__fish_ratash_using_subcommand logs; and not __fish_seen_subcommand_from status clear config" -l filter -d 'Match log messages ignoring case' -r
complete -c ratash -n "__fish_ratash_using_subcommand logs; and not __fish_seen_subcommand_from stats status clear config" -l timeout -d 'Stop following after this duration (up to 5m)' -r
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from list" -l filter -d 'Match the name or Rule String ignoring case' -r
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from list" -l limit -d 'Limit the number of matching records' -r
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from list" -l offset -d 'Skip matching records from the start' -r
complete -c ratash -n "__fish_ratash_using_subcommand proxy; and not __fish_seen_subcommand_from groups list select" -f -a "groups" -d 'List Proxy Groups and their selected Nodes'
complete -c ratash -n "__fish_ratash_using_subcommand proxy; and __fish_seen_subcommand_from groups" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand proxy; and __fish_seen_subcommand_from groups" -l filter -d 'Match the name or Rule String ignoring case' -r
complete -c ratash -n "__fish_ratash_using_subcommand proxy; and __fish_seen_subcommand_from groups" -l limit -d 'Limit the number of matching records' -r
complete -c ratash -n "__fish_ratash_using_subcommand proxy; and __fish_seen_subcommand_from groups" -l offset -d 'Skip matching records from the start' -r
complete -c ratash -n "__fish_ratash_using_subcommand proxy; and __fish_seen_subcommand_from groups" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand proxy; and __fish_seen_subcommand_from list" -l filter -d 'Match the name or Rule String ignoring case' -r
complete -c ratash -n "__fish_ratash_using_subcommand proxy; and __fish_seen_subcommand_from list" -l limit -d 'Limit the number of matching records' -r
complete -c ratash -n "__fish_ratash_using_subcommand proxy; and __fish_seen_subcommand_from list" -l offset -d 'Skip matching records from the start' -r
complete -c ratash -n "__fish_ratash_using_subcommand proxy; and __fish_seen_subcommand_from list" -l sort -d 'Sort by delay with fresh samples first' -r
complete -c ratash -n "__fish_ratash_using_subcommand latency; and __fish_seen_subcommand_from list" -l filter -d 'Match the name or Rule String ignoring case' -r
complete -c ratash -n "__fish_ratash_using_subcommand latency; and __fish_seen_subcommand_from list" -l limit -d 'Limit the number of matching records' -r
complete -c ratash -n "__fish_ratash_using_subcommand latency; and __fish_seen_subcommand_from list" -l offset -d 'Skip matching records from the start' -r
complete -c ratash -n "__fish_ratash_using_subcommand latency; and __fish_seen_subcommand_from list" -l sort -d 'Sort by delay with fresh samples first' -r
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from list" -l filter -d 'Match the name or Rule String ignoring case' -r
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from list" -l limit -d 'Limit the number of matching records' -r
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from list" -l offset -d 'Skip matching records from the start' -r
complete -c ratash -n "__fish_ratash_using_subcommand rule; and __fish_seen_subcommand_from list" -l target -d 'Match a case-sensitive Policy Target' -r
complete -c ratash -n "__fish_ratash_using_subcommand latency; and not __fish_seen_subcommand_from list probe show" -f -a "probe" -d 'Schedule a Delay Probe for one Node or all eligible Nodes'
complete -c ratash -n "__fish_ratash_using_subcommand latency; and __fish_seen_subcommand_from probe" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand latency; and __fish_seen_subcommand_from probe" -l wait -d 'Wait up to 30 seconds for new results'
complete -c ratash -n "__fish_ratash_using_subcommand latency; and __fish_seen_subcommand_from probe" -l expected-generation -d 'Reject a different Runtime Generation' -r
complete -c ratash -n "__fish_ratash_using_subcommand latency; and __fish_seen_subcommand_from probe" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_needs_command" -f -a "route" -d 'Inspect routing evidence'
complete -c ratash -n "__fish_ratash_using_subcommand route; and not __fish_seen_subcommand_from explain" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand route; and not __fish_seen_subcommand_from explain" -f -a "explain" -d 'Show observed routes and possible static rules for one host'
complete -c ratash -n "__fish_ratash_using_subcommand route; and __fish_seen_subcommand_from explain" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand route; and __fish_seen_subcommand_from explain" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_needs_command" -f -a "doctor" -d 'Check local health and routing, optionally probe one host'
complete -c ratash -n "__fish_ratash_using_subcommand doctor" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand doctor" -l host -d 'Send DNS and HTTPS probes for a domain, including a loopback proxy check when available' -r
complete -c ratash -n "__fish_ratash_using_subcommand doctor" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand help; and __fish_seen_subcommand_from agent" -l json -d 'Emit the agent contract as JSON'
complete -c ratash -n "__fish_ratash_using_subcommand help; and __fish_seen_subcommand_from agent" -f -a "routing troubleshooting"
complete -c ratash -n "__fish_ratash_using_subcommand logs; and not __fish_seen_subcommand_from stats status clear config" -f -a "stats" -d 'Summarize archived logs and likely failures'
complete -c ratash -n "__fish_ratash_using_subcommand logs; and not __fish_seen_subcommand_from stats status clear config" -f -a "status" -d 'Inspect local log storage and coverage'
complete -c ratash -n "__fish_ratash_using_subcommand logs; and not __fish_seen_subcommand_from stats status clear config" -f -a "config" -d 'Change local log retention and persistence'
complete -c ratash -n "__fish_ratash_using_subcommand logs; and not __fish_seen_subcommand_from stats status clear config" -f -a "clear" -d 'Delete archived logs and loss counters'
complete -c ratash -n "__fish_ratash_using_subcommand logs; and not __fish_seen_subcommand_from status clear config" -l since -d 'Start history at a duration ago, a local time or RFC3339' -r
complete -c ratash -n "__fish_ratash_using_subcommand logs; and not __fish_seen_subcommand_from status clear config" -l until -d 'End history before this time' -r
complete -c ratash -n "__fish_ratash_using_subcommand logs; and not __fish_seen_subcommand_from status clear config" -l level -d 'Match one log level' -r
complete -c ratash -n "__fish_ratash_using_subcommand logs; and not __fish_seen_subcommand_from status clear config stats" -l limit -d 'Limit the number of history records' -r
complete -c ratash -n "__fish_ratash_using_subcommand logs; and not __fish_seen_subcommand_from status clear config stats" -l offset -d 'Skip matching history records' -r
complete -c ratash -n "__fish_ratash_using_subcommand logs; and __fish_seen_subcommand_from config" -l enabled -d 'Enable or disable persistence' -r
complete -c ratash -n "__fish_ratash_using_subcommand logs; and __fish_seen_subcommand_from config" -l days -d 'Set retention in days' -r
complete -c ratash -n "__fish_ratash_using_subcommand logs; and __fish_seen_subcommand_from config" -l max-mb -d 'Set history capacity in MiB' -r
complete -c ratash -n "__fish_ratash_using_subcommand logs; and __fish_seen_subcommand_from config" -l minimum -d 'Set minimum persisted level' -r
complete -c ratash -n "__fish_ratash_needs_command" -f -a "config" -d 'Inspect or preview layered configuration'
complete -c ratash -n "__fish_ratash_using_subcommand config; and not __fish_seen_subcommand_from show import" -f -a "show" -d 'Show current settings and the local YAML path'
complete -c ratash -n "__fish_ratash_using_subcommand config; and __fish_seen_subcommand_from show" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand config; and __fish_seen_subcommand_from show" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand config; and not __fish_seen_subcommand_from show import" -f -a "import" -d 'Preview a local YAML replacement from standard input'
complete -c ratash -n "__fish_ratash_using_subcommand config; and __fish_seen_subcommand_from import" -l json -d 'Emit a versioned JSON document or NDJSON stream'
complete -c ratash -n "__fish_ratash_using_subcommand config; and __fish_seen_subcommand_from import" -s h -l help -d 'Print help'
complete -c ratash -n "__fish_ratash_using_subcommand config; and __fish_seen_subcommand_from import" -l dry-run -d 'Validate without issuing an apply ID'
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from remove" -l dry-run -d 'Validate without issuing an apply ID'
complete -c ratash -n "__fish_ratash_using_subcommand config; and __fish_seen_subcommand_from import" -l expected-generation -d 'Reject a different Runtime Generation' -r
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from remove" -l expected-generation -d 'Reject a different Runtime Generation' -r
complete -c ratash -n "__fish_ratash_using_subcommand config; and __fish_seen_subcommand_from import" -l check-host -d 'Require a successful HTTPS check for this host on preview and apply' -r
complete -c ratash -n "__fish_ratash_using_subcommand profile; and __fish_seen_subcommand_from remove" -l check-host -d 'Require a successful HTTPS check for this host on preview and apply' -r
complete -c ratash -n "__fish_ratash_using_subcommand config; and __fish_seen_subcommand_from import" -l stdin -d 'Read local YAML from standard input'
