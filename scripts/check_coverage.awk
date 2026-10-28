# Go may emit the same block for multiple test packages with -coverpkg.
# Count each block once, covered if any test executed it.
NR > 1 {
    statements[$1] = $2
    hits[$1] += $3
}

END {
    for (block in statements) {
        total += statements[block]
        if (hits[block] > 0) {
            covered += statements[block]
        }
    }
    if (total == 0) {
        print "FAIL: no statements in coverage profile"
        exit 1
    }
    passed = covered * 100 > total * 50
    printf "%s: statement coverage %.2f%% (%d/%d), required > 50%%\n", \
        passed ? "PASS" : "FAIL", covered * 100 / total, covered, total
    exit !passed
}
