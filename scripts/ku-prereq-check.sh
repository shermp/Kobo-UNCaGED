#!/bin/sh

KU_DIR=/mnt/onboard/.adds/kobo-uncaged
# Inport logmsg function
. ${KU_DIR}/scripts/ku-lib.sh

# NickelMenu runs these checks before Kobo UNCaGED and its log exist. A failed check ends in an error
# box, or in a restart to install NickelDBus, and left no trace: a Kobo that restarts on every start
# gave nothing to look at. Failed checks are therefore recorded in a small file of their own.
KU_PREREQ_LOG=${KU_DIR}/ku-prereq.log
[ -z "$KU_LOGFILE" ] && KU_LOGFILE="$KU_PREREQ_LOG"

# What this Kobo is, and how many update packages it has installed so far. The count goes up by one
# each time the Kobo installs a package at start-up, so two failed checks with the same count mean
# the NickelDBus package copied after the first one was not installed.
log_context() {
    IFS=',' read -r serial v2 fw v4 v5 model < /mnt/onboard/.kobo/version
    installs="no install record"
    [ -f /usr/local/Kobo/install.log ] && installs="$(wc -l < /usr/local/Kobo/install.log) package(s) installed so far"
    pkg="present"
    [ -f "${KU_DIR}/NickelDBus/ndb-kr.tgz" ] || pkg="MISSING"
    logmsg "I" "Firmware ${fw}, model ${model}; ${installs}; NickelDBus package in Kobo UNCaGED's folder: ${pkg}"
    # Keep the file short
    if [ "$KU_LOGFILE" = "$KU_PREREQ_LOG" ] && [ "$(wc -l < "$KU_PREREQ_LOG")" -gt 200 ] ; then
        tail -n 100 "$KU_PREREQ_LOG" > "${KU_PREREQ_LOG}.tmp" && mv -f "${KU_PREREQ_LOG}.tmp" "$KU_PREREQ_LOG"
    fi
}

while getopts 'fn' o
do
    case $o in
        f)
            fw_satisfies "4.13.12638" && exit 0
            logmsg "E" "Firmware 4.13.12638 or newer is required"
            log_context
            exit 1
            ;;
        n)
            ndb_installed && exit 0
            log_context
            exit 1
            ;;
    esac
done
