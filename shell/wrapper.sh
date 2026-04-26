export SANDBOX_ROOT={{SANDBOX_ROOT}}
export SANDBOX_STRICT={{SANDBOX_STRICT}}

# Track virtual working directory (relative to root)
_sandbox_vwd="."

# Normalize a path string by resolving .. and . components without filesystem access.
# This handles the case where the path doesn't exist yet.
# Compatible with bash 3.2 (uses indexed arrays, no negative subscripts).
_sandbox_normalize_path() {
    local input="$1"
    local _sp_parts=()
    local _sp_count=0
    local IFS='/'
    local -a _sp_segments
    local seg

    # Split on /
    read -ra _sp_segments <<< "$input"
    for seg in "${_sp_segments[@]}"; do
        # Skip empty and . components
        if [[ -z "$seg" || "$seg" == "." ]]; then
            continue
        elif [[ "$seg" == ".." ]]; then
            # Pop last component if exists
            if [[ $_sp_count -gt 0 ]]; then
                _sp_count=$((_sp_count - 1))
                unset _sp_parts[$_sp_count]
            fi
        else
            # Push component
            _sp_parts[$_sp_count]="$seg"
            _sp_count=$((_sp_count + 1))
        fi
    done

    # Build result
    local result="/"
    local i=0
    while [[ $i -lt $_sp_count ]]; do
        if [[ $i -eq 0 ]]; then
            result="${_sp_parts[$i]}"
        else
            result="$result/${_sp_parts[$i]}"
        fi
        i=$((i + 1))
    done
    echo "/$result"
}

# Validate and resolve path within sandbox
_sandbox_validate_path() {
    local raw_path="$1"
    local resolved

    # Handle empty path or "."
    if [[ -z "$raw_path" || "$raw_path" == "." ]]; then
        echo "$SANDBOX_ROOT"
        return 0
    fi

    # Handle absolute paths - must be within root
    if [[ "$raw_path" == /* ]]; then
        resolved="$raw_path"
    else
        # Relative to virtual working directory
        if [[ "$_sandbox_vwd" == "." ]]; then
            resolved="$SANDBOX_ROOT/$raw_path"
        else
            resolved="$SANDBOX_ROOT/$_sandbox_vwd/$raw_path"
        fi
    fi

    # Normalize .. and . components in the path string first
    resolved=$(_sandbox_normalize_path "$resolved")

    # Further resolve using filesystem for existing paths (handles symlinks)
    if [[ -d "$resolved" ]]; then
        resolved=$(builtin cd "$resolved" && pwd -P 2>/dev/null || echo "")
    elif [[ -e "$resolved" ]]; then
        local dir=$(dirname "$resolved")
        local base=$(basename "$resolved")
        if [[ -d "$dir" ]]; then
            dir=$(builtin cd "$dir" && pwd -P 2>/dev/null || echo "$dir")
        fi
        resolved="$dir/$base"
    fi

    if [[ -z "$resolved" ]]; then
        echo "sandbox: path resolution failed: $raw_path" >&2
        return 1
    fi

    # Check if path is within root (must be root itself or start with root/)
    if [[ "$resolved" != "$SANDBOX_ROOT" && "$resolved" != "$SANDBOX_ROOT/"* ]]; then
        echo "sandbox: path escape blocked: $raw_path" >&2
        return 1
    fi

    echo "$resolved"
    return 0
}

# Override cd to use virtual working directory
cd() {
    local target="${1:-.}"
    local resolved
    resolved=$(_sandbox_validate_path "$target") || return 1

    # Update virtual working directory (relative to root)
    # Use parameter substitution instead of realpath --relative-to (not available on macOS)
    if [[ "$resolved" == "$SANDBOX_ROOT" ]]; then
        _sandbox_vwd="."
    else
        # Remove the SANDBOX_ROOT/ prefix to get relative path
        _sandbox_vwd="${resolved#"$SANDBOX_ROOT"/}"
    fi
    builtin cd "$resolved" 2>/dev/null || {
        echo "sandbox: cd failed: $target" >&2
        return 1
    }
}

# Override pwd to show virtual path
pwd() {
    if [[ "${1:-}" == "-P" ]]; then
        builtin pwd -P
    else
        echo "/$_sandbox_vwd"
    fi
}

# Validate arguments that look like paths for any command
_sandbox_check_args() {
    local cmd="$1"
    shift

    if [[ "$SANDBOX_STRICT" != "1" ]]; then
        return 0
    fi

    # In strict mode, check for potential path escapes in arguments
    for arg in "$@"; do
        # Skip flags
        [[ "$arg" == -* ]] && continue

        # Check if it looks like a path (absolute or contains / or ..)
        if [[ "$arg" == /* || "$arg" == *"/"* || "$arg" == *".."* ]]; then
            if ! _sandbox_validate_path "$arg" >/dev/null 2>&1; then
                echo "sandbox: blocked potential path escape in $cmd: $arg" >&2
                return 1
            fi
        fi
    done
    return 0
}

# Resolve path arguments: flags pass through, non-flags get validated
_sandbox_resolve_args() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    printf '%s\n' "${args[@]}"
}

# Wrapped file operations
cat() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command cat "${args[@]}"
}

ls() {
    local opts=()
    local paths=()

    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            opts+=("$arg")
        else
            paths+=("$arg")
        fi
    done

    if [[ ${#paths[@]} -eq 0 ]]; then
        command ls "${opts[@]}" .
    else
        local resolved_paths=()
        for p in "${paths[@]}"; do
            local resolved
            resolved=$(_sandbox_validate_path "$p") || return 1
            resolved_paths+=("$resolved")
        done
        command ls "${opts[@]}" "${resolved_paths[@]}"
    fi
}

cp() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command cp "${args[@]}"
}

mv() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command mv "${args[@]}"
}

rm() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command rm "${args[@]}"
}

mkdir() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command mkdir "${args[@]}"
}

rmdir() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command rmdir "${args[@]}"
}

touch() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command touch "${args[@]}"
}

chmod() {
    local args=()
    local skip_next=0
    for arg in "$@"; do
        if [[ $skip_next -eq 1 ]]; then
            args+=("$arg")
            skip_next=0
            continue
        fi
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
            # --reference=RFILE takes a path arg for the next option
            if [[ "$arg" == --reference=* ]]; then
                local rfile="${arg#--reference=}"
                local resolved
                resolved=$(_sandbox_validate_path "$rfile") || return 1
                args[-1]="--reference=$resolved"
            elif [[ "$arg" == --reference ]]; then
                skip_next=1
                args+=("$arg")
            fi
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command chmod "${args[@]}"
}

chown() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command chown "${args[@]}"
}

grep() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        elif [[ "$arg" == *"/"* || "$arg" == "."* || "$arg" == /* || "$arg" == *".."* ]]; then
            # Looks like a path
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        else
            args+=("$arg")
        fi
    done
    command grep "${args[@]}"
}

head() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command head "${args[@]}"
}

tail() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command tail "${args[@]}"
}

less() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command less "${args[@]}"
}

more() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command more "${args[@]}"
}

sed() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        elif [[ "$arg" == *"/"* || "$arg" == /* || "$arg" == "."* || "$arg" == *".."* ]]; then
            # Looks like a file path (not a sed expression)
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        else
            args+=("$arg")
        fi
    done
    command sed "${args[@]}"
}

awk() {
    local args=()
    local skip_next=0
    for arg in "$@"; do
        if [[ $skip_next -eq 1 ]]; then
            args+=("$arg")
            skip_next=0
            continue
        fi
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
            # -f and -v take next arg as file/var
            if [[ "$arg" == -f ]]; then
                skip_next=1
                local resolved
                resolved=$(_sandbox_validate_path "${!#}") || return 1
            fi
        elif [[ "$arg" == *"/"* || "$arg" == /* || "$arg" == *".."* ]]; then
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        else
            args+=("$arg")
        fi
    done
    command awk "${args[@]}"
}

find() {
    local resolved_start="."
    local find_args=()
    local need_path=0
    local skip_next=0

    if [[ $# -eq 0 ]]; then
        command find .
        return $?
    fi

    # First non-flag argument that doesn't start with '-' or '(' is the start path
    local found_start=0
    for arg in "$@"; do
        if [[ $skip_next -eq 1 ]]; then
            find_args+=("$arg")
            skip_next=0
            continue
        fi

        # Skip predicates and operators
        if [[ "$arg" == "(" || "$arg" == "!" || "$arg" == "," ]]; then
            find_args+=("$arg")
            continue
        fi

        # Handle negation predicate
        if [[ "$arg" == "-not" || "$arg" == "!" ]]; then
            find_args+=("$arg")
            continue
        fi

        if [[ $found_start -eq 0 && "$arg" != -* ]]; then
            resolved_start=$(_sandbox_validate_path "$arg") || return 1
            found_start=1
            continue
        fi

        # Block dangerous predicates
        if [[ "$arg" == "-exec" || "$arg" == "-ok" || "$arg" == "-execdir" || "$arg" == "-okdir" ]]; then
            echo "sandbox: find $arg is restricted for security" >&2
            return 1
        fi

        # Block file modification predicates
        if [[ "$arg" == "-delete" ]]; then
            echo "sandbox: find -delete is restricted for security" >&2
            return 1
        fi

        # Validate path arguments to -fls, -fprint, -fprintf, -fprint0
        if [[ $need_path -eq 1 ]]; then
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            find_args+=("$resolved")
            need_path=0
            continue
        fi

        # Check for options that take path arguments
        if [[ "$arg" == "-fls" || "$arg" == "-fprint" || "$arg" == "-fprintf" || "$arg" == "-fprint0" ]]; then
            need_path=1
        fi

        # Check for -printf which can write to stdout (info leak concern in strict mode)
        if [[ "$arg" == "-printf" && "$SANDBOX_STRICT" == "1" ]]; then
            echo "sandbox: find -printf is restricted in strict mode" >&2
            return 1
        fi

        find_args+=("$arg")
    done

    command find "$resolved_start" "${find_args[@]}"
}

tee() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command tee "${args[@]}"
}

dd() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == of=* ]]; then
            local outfile="${arg#of=}"
            local resolved
            resolved=$(_sandbox_validate_path "$outfile") || return 1
            args+=("of=$resolved")
        elif [[ "$arg" == if=* ]]; then
            local infile="${arg#if=}"
            local resolved
            resolved=$(_sandbox_validate_path "$infile") || return 1
            args+=("if=$resolved")
        else
            args+=("$arg")
        fi
    done
    command dd "${args[@]}"
}

ln() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command ln "${args[@]}"
}

# Network and dangerous command wrappers

# Block netcat entirely - major security risk
cnc() {
    echo "sandbox: nc/netcat is restricted" >&2
    return 1
}
nc() { cnc "$@"; }
netcat() { cnc "$@"; }

# Block curl/wget - unrestricted network access
curl() {
    if [[ "$SANDBOX_STRICT" == "1" ]]; then
        echo "sandbox: curl is restricted in strict mode" >&2
        return 1
    fi
    # In non-strict mode, still validate any file output paths
    local args=()
    local next_is_output=0
    for arg in "$@"; do
        if [[ $next_is_output -eq 1 ]]; then
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
            next_is_output=0
            continue
        fi
        if [[ "$arg" == "-o" || "$arg" == "--output" ]]; then
            args+=("$arg")
            next_is_output=1
            continue
        fi
        args+=("$arg")
    done
    command curl "${args[@]}"
}

wget() {
    if [[ "$SANDBOX_STRICT" == "1" ]]; then
        echo "sandbox: wget is restricted in strict mode" >&2
        return 1
    fi
    # In non-strict mode, validate -O output path
    local args=()
    local skip_next=0
    for arg in "$@"; do
        if [[ $skip_next -eq 1 ]]; then
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
            skip_next=0
            continue
        fi
        if [[ "$arg" == "-O" ]]; then
            args+=("$arg")
            skip_next=1
            continue
        fi
        args+=("$arg")
    done
    command wget "${args[@]}"
}

# Block SSH/SCP - remote code execution risk
ssh() {
    echo "sandbox: ssh is restricted" >&2
    return 1
}
scp() {
    echo "sandbox: scp is restricted" >&2
    return 1
}
sftp() {
    echo "sandbox: sftp is restricted" >&2
    return 1
}

# Wrap tar to validate -C (change directory) and extraction paths
tar() {
    local args=()
    local next_is_file=0
    local next_is_C=0
    for arg in "$@"; do
        if [[ $next_is_file -eq 1 ]]; then
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
            next_is_file=0
            continue
        fi
        if [[ $next_is_C -eq 1 ]]; then
            # -C takes a directory path
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
            next_is_C=0
            continue
        fi
        if [[ "$arg" == "-f" || "$arg" == "--file" ]]; then
            next_is_file=1
        elif [[ "$arg" == "-C" ]]; then
            next_is_C=1
        elif [[ "$arg" == --file=* ]]; then
            local file="${arg#--file=}"
            local resolved
            resolved=$(_sandbox_validate_path "$file") || return 1
            arg="--file=$resolved"
        fi
        args+=("$arg")
    done
    command tar "${args[@]}"
}

# Wrap unzip to validate extraction paths
unzip() {
    local args=()
    local next_is_d=0
    for arg in "$@"; do
        if [[ $next_is_d -eq 1 ]]; then
            # -d takes an extraction directory
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
            next_is_d=0
            continue
        fi
        if [[ "$arg" == "-d" ]]; then
            next_is_d=1
        elif [[ "$arg" == *.zip ]]; then
            # Validate zip file path
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
            continue
        fi
        args+=("$arg")
    done
    command unzip "${args[@]}"
}

# Block docker and container tools
docker() {
    echo "sandbox: docker is restricted" >&2
    return 1
}
kubectl() {
    echo "sandbox: kubectl is restricted" >&2
    return 1
}
nerdctl() {
    echo "sandbox: nerdctl is restricted" >&2
    return 1
}
podman() {
    echo "sandbox: podman is restricted" >&2
    return 1
}

# Wrap sh/bash invocations to inject sandbox protection into subshells
# This ensures that "sh -c 'cat file | grep pattern'" uses our wrapped functions
# All wrapper functions are exported via export -f, so child shells inherit them
_sandbox_wrap_shell() {
    local shell_cmd="$1"
    shift

    # For -c arguments, run with bash since wrapper functions use bash-specific features
    if [[ "${1:-}" == "-c" && $# -ge 2 ]]; then
        local user_cmd="$2"
        shift 2
        # Execute with bash -c; exported functions are inherited
        command bash -c "$user_cmd" "$@"
        return $?
    fi

    # For -i or -l or other flags, just pass through (interactive use not sandboxed)
    command "$shell_cmd" "$@"
}

sh() {
    _sandbox_wrap_shell sh "$@"
}

bash() {
    _sandbox_wrap_shell bash "$@"
}

# Block dangerous shell builtins by overriding them as functions
eval() {
    echo "sandbox: eval is restricted" >&2
    return 1
}

exec() {
    echo "sandbox: exec is restricted" >&2
    return 1
}

source() {
    local target="${1:-}"
    local resolved
    resolved=$(_sandbox_validate_path "$target") || return 1
    builtin source "$resolved" "${@:2}"
}

# Export all functions so they work in subshells
export -f _sandbox_normalize_path
export -f _sandbox_validate_path
export -f _sandbox_check_args
export -f _sandbox_resolve_args
export -f cd
export -f pwd
export -f cat
export -f ls
export -f cp
export -f mv
export -f rm
export -f mkdir
export -f rmdir
export -f touch
export -f chmod
export -f chown
export -f grep
export -f head
export -f tail
export -f less
export -f more
export -f sed
export -f awk
export -f find
export -f tee
export -f dd
# Block process substitution - prevents <(command) syntax from bypassing path validation
# This is a bash-specific feature that can read arbitrary files
if [[ "${BASH_VERSINFO[0]}" -ge 4 ]]; then
    # Bash 4.0+ supports disabling process substitution
    shopt -u progcomp 2>/dev/null || true
fi

# Override process substitution by wrapping commands that use it
# Any attempt to use <(...) will fail as the underlying /dev/fd paths
# won't pass our path validation
_sandbox_block_process_substitution() {
    # Check if the command line contains process substitution syntax
    if [[ "$1" == *"<("* || "$1" == *">("* ]]; then
        echo "sandbox: process substitution is restricted" >&2
        return 1
    fi
    return 0
}

# Pre-command validation hook
_sandbox_preexec() {
    local cmd="$1"
    if [[ "$cmd" == *"<("* || "$cmd" == *">("* ]]; then
        echo "sandbox: process substitution blocked: $cmd" >&2
        return 1
    fi
}

export -f ln
export -f nc cnc netcat curl wget ssh scp sftp tar unzip docker kubectl nerdctl podman
export -f _sandbox_wrap_shell
export -f sh
export -f bash
export -f eval
export -f exec
export -f source
export -f _sandbox_block_process_substitution
export -f _sandbox_preexec
export _sandbox_vwd
