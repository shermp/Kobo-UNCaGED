#!/bin/sh

KU_DIR=/mnt/onboard/.adds/kobo-uncaged
KU_BIN=${KU_DIR}/bin/ku
SQLITE_BIN=${KU_DIR}/bin/sqlite3
NICKEL_DB=/mnt/onboard/.kobo/KoboReader.sqlite

KU_REPL_MD=${KU_DIR}/replace-book.sql
KU_UPDATE_MD=${KU_DIR}/updated-md.sql
# Kobo UNCaGED writes how it ended to this file, for the closing dialog. Not a .txt: nickel imports text files
# as books when it is allowed to look into .adds
KU_RESULT=${KU_DIR}/ku.result

# Keep the log of the previous run as <log>.1, so that the log of a run that went wrong
# is still there after Kobo UNCaGED has been started again
[ -n "$KU_LOGFILE" ] && [ -f "$KU_LOGFILE" ] && mv -f "$KU_LOGFILE" "${KU_LOGFILE}.1"
[ -f "$KU_RESULT" ] && rm "$KU_RESULT"

# Inport logmsg function
. ${KU_DIR}/scripts/ku-lib.sh

delete_dir() {
    del_dir="$1"
    # Protect against deleting anything outside of the ku directory
    case "$del_dir" in
        "/mnt/onboard/.adds/kobo-uncaged/"*)
            if [ -d "$del_dir" ] ; then
                logmsg "I" "Directory ${del_dir} exists. Deleting..."
                rm -rf "$del_dir"
            fi
            ;;
        *) logmsg "W" "${del_dir} not in ${KU_DIR}. Not deleting" ;;
    esac
}

# Cleanup 'static' and 'template' directories from older versions
delete_dir "${KU_DIR}/static"
delete_dir "${KU_DIR}/templates"

call_sqlite() {
    sql_file="$1"
    sqlite_err=$($SQLITE_BIN $NICKEL_DB 2>&1 >/dev/null <<EOF
.timeout 3000
.read ${sql_file}
EOF
)
    sqlite_res=$?
    if [ $sqlite_res -ne 0 ] ; then 
        logmsg "E" "$sqlite_err" 5000
    fi
}

# In case we aren't launched with NickelMenu, check that NickelDBus is
# installed and available before continuing
if ! ndb_installed ; then
    logmsg "C" "NickelDBus not installed. Aborting."
    exit 1
fi

# Ensure before beginning that any sql files from prior runs are removed
[ -f $KU_REPL_MD ] && rm $KU_REPL_MD
[ -f $KU_UPDATE_MD ] && rm $KU_UPDATE_MD

# For some reason, kobo's don't enable the loopback network interface
# We take care of it here
ip link set lo up
logmsg "I" "Enabled loopback interface"

# The zip file may not contain the 'config' directory, so ensure it is created
[ -d "${KU_DIR}/config" ] || mkdir "${KU_DIR}/config"

cd ${KU_DIR}

logmsg "I" "Starting Kobo UNCaGED" 1000
# Anything 'ku' prints as an error goes to the log as well: if it crashes, that is the only place
# the reason appears.
if [ -n "$KU_LOGFILE" ] ; then
    KU_RESULTFILE="$KU_RESULT" $KU_BIN 2>>"$KU_LOGFILE"
else
    KU_RESULTFILE="$KU_RESULT" $KU_BIN
fi
KU_RES=$?
logmsg "I" "Kobo UNCaGED exited with code ${KU_RES}"
# Get everything KU wrote (books, settings, log) onto the disk before anything else happens. The Kobo's
# shutdown script repairs the storage without flushing it first, which empties files still waiting in memory.
sync
if [ "$KU_RES" -eq 0 ] ; then
    if [ -f $KU_REPL_MD ] ; then
        logmsg "I" "Updating replacement book filesize(s)" 1000
        call_sqlite "$KU_REPL_MD"
    fi
    # Always run library rescan, just in case. Especially to catch book deletion
    logmsg "I" "Running library rescan" 1000
    qndb -s pfmDoneProcessing -m pfmRescanBooksFull
    if [ -f $KU_REPL_MD ] || [ -f $KU_UPDATE_MD ] ; then
        if [ -f $KU_UPDATE_MD ] ; then
            logmsg "I" "Updating metadata" 1000
            call_sqlite "$KU_UPDATE_MD"
            logmsg "I" "Running library rescan after metadata update" 1000
            qndb -s pfmDoneProcessing -m pfmRescanBooksFull
        fi
        logmsg "I" "Metadata updated"
    fi
    [ -f $KU_REPL_MD ] && rm $KU_REPL_MD
    [ -f $KU_UPDATE_MD ] && rm $KU_UPDATE_MD
elif [ "$KU_RES" -eq 250 ] ; then
    logmsg "I" "Running precautionary library rescan" 1000
    qndb -s pfmDoneProcessing -m pfmRescanBooksFull
fi

cd -

# Disable the loopback interface when we are done
ip link set lo down
logmsg "I" "Disabled loopback interface"

# End with a confirmation dialog. Saves the user having to keep an eagle eye on the screen
# to know when KU has finished. If KU did not finish normally, the dialog says what happened
# and what to try, instead of "Finished!". The dialog shows its text as rich text: a line break
# is "<br>", and "&" and "<" in the message have to be escaped.
KU_LOG_HINT=""
[ -n "$KU_LOGFILE" ] && KU_LOG_HINT="<br>Details are in the log file: ${KU_LOGFILE#/mnt/onboard/}"
KU_MSG="Finished!"
if [ -f "$KU_RESULT" ] ; then
    case "$(sed -n 1p "$KU_RESULT")" in
        ok|exited) ;;
        *)
            KU_MSG="$(sed -n '2,$p' "$KU_RESULT" | sed -e 's/&/\&amp;/g' -e 's/</\&lt;/g' | awk '{printf "%s<br>", $0}')${KU_LOG_HINT}"
            ;;
    esac
elif [ "$KU_RES" -ne 0 ] && [ "$KU_RES" -ne 10 ] ; then
    # No result file: an older or crashed 'ku'
    KU_MSG="Kobo UNCaGED stopped with an error (code ${KU_RES}).<br>${KU_LOG_HINT}"
fi
[ "$KU_MSG" = "Finished!" ] || logmsg "E" "Kobo UNCaGED did not finish normally (exit code ${KU_RES})"
sync
qndb -m dlgConfirmAccept "Kobo UNCaGED" "$KU_MSG" "Continue"
