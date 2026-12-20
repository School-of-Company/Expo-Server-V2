#!/bin/bash
# 이관 결과(out/Expo-Server-V2)가 원본(work/<repo>.git)과 같은지 검사한다. restructure.sh 전에 돌린다.
cd "$(dirname "$0")"
OUT=out/Expo-Server-V2
fail=0; bad() { echo "FAIL: $*"; fail=1; }
[ -d $OUT/.git ] || { echo "FAIL: $OUT 없음"; exit 1; }
PAT='(?<![\w/])#\d+'
total_main=1; total_dev=1; folders=""
while read folder repo; do
  folders="$folders $folder"
  SRC=work/$repo.git; RW=work/$folder-rewritten
  for B in main develop; do
    SB=$B; git -C $SRC rev-parse -q --verify refs/heads/$SB >/dev/null || SB=main
    n=$(git -C $SRC rev-list --count $SB)
    [ $B = main ] && total_main=$((total_main+n+1)) || total_dev=$((total_dev+n+1))
    # a. 내용 동일
    [ "$(git -C $OUT rev-parse $B:$folder 2>/dev/null)" = "$(git -C $SRC rev-parse $SB^{tree})" ] || bad "$folder@$B 트리가 원본 $SB 와 다름"
    # b. 커밋 수 보존
    [ "$(git -C $RW rev-list --count $SB)" = "$n" ] || bad "$folder@$SB 커밋 수 $(git -C $RW rev-list --count $SB) != $n"
    # c. 작성자·날짜 보존
    [ "$(git -C $RW log --format='%ae|%an|%at|%ce|%ct' $SB | sort | shasum)" = "$(git -C $SRC log --format='%ae|%an|%at|%ce|%ct' $SB | sort | shasum)" ] || bad "$folder@$SB 작성자/날짜 목록이 다름"
    # f. 메시지 치환
    left=$(git -C $RW log --format=%B $SB | perl -ne "print if m{$PAT}" | wc -l | tr -d ' ')
    [ "$left" = 0 ] || bad "$folder@$SB 치환 안 된 #번호 $left 줄"
    srcn=$(git -C $SRC log --format=%B $SB | perl -ne "print if m{$PAT}" | wc -l | tr -d ' ')
    newn=$(git -C $RW log --format=%B $SB | grep -c "School-of-Company/$repo#[0-9]")
    [ "$newn" -ge "$srcn" ] || bad "$folder@$SB 치환된 줄 $newn < 원본 $srcn"
  done
  # d. 태그
  st=$(git -C $SRC tag | wc -l | tr -d ' '); ot=$(git -C $OUT tag -l "$folder/*" | wc -l | tr -d ' ')
  [ "$st" = "$ot" ] || bad "$folder 태그 $ot != $st"
done < repos.txt
# e. 루트에는 폴더 11개만
want=$(echo $folders | tr ' ' '\n' | sort | tr '\n' ' ')
for B in main develop; do
  got=$(git -C $OUT ls-tree --name-only $B | sort | tr '\n' ' ')
  [ "$got" = "$want" ] || bad "$B 루트 항목: $got"
done
[ "$(git -C $OUT rev-list --count main)" = "$total_main" ] || bad "main 전체 커밋 $(git -C $OUT rev-list --count main) != $total_main"
[ "$(git -C $OUT rev-list --count develop)" = "$total_dev" ] || bad "develop 전체 커밋 $(git -C $OUT rev-list --count develop) != $total_dev"
[ "$(git -C $OUT tag | grep -vc /)" = 0 ] || bad "접두사 없는 태그가 있음"
[ $fail = 0 ] && echo "verify: OK (main $total_main, develop $total_dev 커밋)"
exit $fail
