_ratash() {
    local i cur prev opts cmd
    COMPREPLY=()
    if [[ "${BASH_VERSINFO[0]}" -ge 4 ]]; then
        cur="$2"
    else
        cur="${COMP_WORDS[COMP_CWORD]}"
    fi
    prev="$3"
    cmd=""
    opts=""

    for i in "${COMP_WORDS[@]:0:COMP_CWORD}"
    do
        case "${cmd},${i}" in
            ",$1")
                cmd="ratash"
                ;;
            ratash,help)
                cmd="ratash__subcmd__help"
                ;;
            ratash,latency)
                cmd="ratash__subcmd__latency"
                ;;
            ratash__subcmd__logs,stats|ratash__subcmd__logs,status|ratash__subcmd__logs,clear|ratash__subcmd__logs,config)
                cmd="ratash__subcmd__logs__subcmd__${i}"
                ;;
            ratash,logs)
                cmd="ratash__subcmd__logs"
                ;;
            ratash,config)
                cmd="ratash__subcmd__config"
                ;;
            ratash__subcmd__config,show|ratash__subcmd__config,import)
                cmd="ratash__subcmd__config__subcmd__${i}"
                ;;
            ratash,profile)
                cmd="ratash__subcmd__profile"
                ;;
            ratash,proxy)
                cmd="ratash__subcmd__proxy"
                ;;
            ratash,restart)
                cmd="ratash__subcmd__restart"
                ;;
            ratash,rule)
                cmd="ratash__subcmd__rule"
                ;;
            ratash,start)
                cmd="ratash__subcmd__start"
                ;;
            ratash,status)
                cmd="ratash__subcmd__status"
                ;;
            ratash,stop)
                cmd="ratash__subcmd__stop"
                ;;
            ratash__subcmd__latency,list)
                cmd="ratash__subcmd__latency__subcmd__list"
                ;;
            ratash__subcmd__latency,show)
                cmd="ratash__subcmd__latency__subcmd__show"
                ;;
            ratash__subcmd__profile,add)
                cmd="ratash__subcmd__profile__subcmd__add"
                ;;
            ratash__subcmd__profile,list)
                cmd="ratash__subcmd__profile__subcmd__list"
                ;;
            ratash__subcmd__profile,remove)
                cmd="ratash__subcmd__profile__subcmd__remove"
                ;;
            ratash__subcmd__profile,use)
                cmd="ratash__subcmd__profile__subcmd__use"
                ;;
            ratash__subcmd__proxy,list)
                cmd="ratash__subcmd__proxy__subcmd__list"
                ;;
            ratash__subcmd__proxy,select)
                cmd="ratash__subcmd__proxy__subcmd__select"
                ;;
            ratash__subcmd__rule,add)
                cmd="ratash__subcmd__rule__subcmd__add"
                ;;
            ratash__subcmd__rule,list)
                cmd="ratash__subcmd__rule__subcmd__list"
                ;;
            ratash__subcmd__rule,remove)
                cmd="ratash__subcmd__rule__subcmd__remove"
                ;;
            ratash__subcmd__rule,replace)
                cmd="ratash__subcmd__rule__subcmd__replace"
                ;;
            ratash,apply)
                cmd="ratash__subcmd__apply"
                ;;
            ratash__subcmd__profile,refresh)
                cmd="ratash__subcmd__profile__subcmd__refresh"
                ;;
            ratash,connections)
                cmd="ratash__subcmd__connections"
                ;;
            ratash__subcmd__connections,list)
                cmd="ratash__subcmd__connections__subcmd__list"
                ;;
            ratash__subcmd__proxy,groups)
                cmd="ratash__subcmd__proxy__subcmd__groups"
                ;;
            ratash__subcmd__latency,probe)
                cmd="ratash__subcmd__latency__subcmd__probe"
                ;;
            ratash,route)
                cmd="ratash__subcmd__route"
                ;;
            ratash__subcmd__route,explain)
                cmd="ratash__subcmd__route__subcmd__explain"
                ;;
            ratash,doctor)
                cmd="ratash__subcmd__doctor"
                ;;
            *)
                ;;
        esac
    done

    case "${cmd}" in
        ratash)
            opts="-h -V --help --version start stop restart status config profile proxy latency rule logs help apply connections route doctor"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 1 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__help)
            opts="-h --help agent"
            if [[ ${COMP_WORDS[2]} == agent ]] ; then
                opts="-h --help --json routing troubleshooting"
            fi
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 2 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__latency)
            opts="-h --help list show probe"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 2 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__latency__subcmd__list)
            opts="--sort --offset --limit --filter -h --json --help"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 3 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__latency__subcmd__show)
            opts="-h --json --help"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 3 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__logs__subcmd__stats)
            opts="-h --help --json --since --until --level --filter"
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__logs__subcmd__status)
            opts="-h --help --json"
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__logs__subcmd__clear)
            opts="-h --help --json"
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__logs__subcmd__config)
            opts="-h --help --json --enabled --days --max-mb --minimum"
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__logs)
            opts="stats status config clear --since --until --level --limit --offset --timeout --filter --tail -h --follow --json --help"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 2 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__config)
            opts="-h --help show import"
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__config__subcmd__show)
            opts="-h --help --json"
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__config__subcmd__import)
            opts="-h --help --json --stdin --expected-generation --dry-run --check-host"
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__profile)
            opts="-h --help add list use remove refresh"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 2 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__profile__subcmd__add)
            opts="--stdin --check-host --expected-generation --dry-run -h --json --help"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 3 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__profile__subcmd__list)
            opts="--offset --limit --filter -h --json --help"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 3 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__profile__subcmd__remove)
            opts="--check-host --dry-run --expected-generation -h --json --help"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 3 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__profile__subcmd__use)
            opts="--check-host --expected-generation --dry-run -h --json --help"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 3 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__proxy)
            opts="-h --help list select groups"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 2 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__proxy__subcmd__list)
            opts="--sort --offset --limit --filter -h --json --help"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 3 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__proxy__subcmd__select)
            opts="--check-host --expected-generation --dry-run -h --json --help"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 3 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__restart)
            opts="-h --json --help"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 2 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__rule)
            opts="-h --help list add replace remove"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 2 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__rule__subcmd__add)
            opts="--check-host --expected-generation --dry-run -h --prepend --append --before --after --json --help"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 3 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                --before)
                    COMPREPLY=($(compgen -f "${cur}"))
                    return 0
                    ;;
                --after)
                    COMPREPLY=($(compgen -f "${cur}"))
                    return 0
                    ;;
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__rule__subcmd__list)
            opts="--target --offset --limit --filter -h --json --help"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 3 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__rule__subcmd__remove)
            opts="--check-host --expected-generation --dry-run -h --json --help"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 3 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__rule__subcmd__replace)
            opts="--check-host --expected-generation --dry-run -h --json --help"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 3 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__start)
            opts="-h --json --help"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 2 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__status)
            opts="-h --json --help"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 2 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__stop)
            opts="-h --json --help"
            if [[ ${cur} == -* || ${COMP_CWORD} -eq 2 ]] ; then
                COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
                return 0
            fi
            case "${prev}" in
                *)
                    COMPREPLY=()
                    ;;
            esac
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__apply)
            opts="--json -h --help"
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__profile__subcmd__refresh)
            opts="--check-host --json --expected-generation --dry-run -h --help"
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__connections)
            opts="-h --help list"
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__connections__subcmd__list)
            opts="--json --limit --host -h --help"
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__proxy__subcmd__groups)
            opts="--json --offset --limit --filter -h --help"
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__latency__subcmd__probe)
            opts="--json --expected-generation --wait -h --help"
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__route)
            opts="-h --help explain"
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__route__subcmd__explain)
            opts="--json -h --help"
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
        ratash__subcmd__doctor)
            opts="--host --json -h --help"
            COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
            return 0
            ;;
    esac
}

if [[ "${BASH_VERSINFO[0]}" -eq 4 && "${BASH_VERSINFO[1]}" -ge 4 || "${BASH_VERSINFO[0]}" -gt 4 ]]; then
    complete -F _ratash -o nosort -o bashdefault -o default ratash
else
    complete -F _ratash -o bashdefault -o default ratash
fi
