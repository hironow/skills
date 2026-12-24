package core

import "testing"

func TestDecideGuardReadsTheShellCodeThatAProgramRuns(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`tar -I 'rm .githooks/pre-push' -cf a.tar x`, DecisionAsk},
		{`tar --to-command='rm .githooks/pre-push' -xf a.tar`, DecisionAsk},
		{`tar -cf a.tar x --checkpoint-action=exec='rm .githooks/pre-push'`, DecisionAsk},
		{`rsync -e 'rm .githooks/pre-push' a b:`, DecisionAsk},
		{`sort --compress-program='rm .githooks/pre-push' a`, DecisionAsk},
		{`rg --pre 'rm .githooks/pre-push' foo`, DecisionAsk},
		{`man -P 'rm .githooks/pre-push' ls`, DecisionAsk},
		{`watch 'rm .githooks/pre-push'`, DecisionAsk},
		{`flock /tmp/l -c 'git push --force'`, DecisionBlock},
		{`tmux send-keys 'git merge x' Enter`, DecisionBlock},
		{`script -qc 'git push --force' /dev/null`, DecisionBlock},
		{`su -c 'rm .githooks/pre-push'`, DecisionAsk},
		{`parallel 'rm {}' ::: .githooks/pre-push`, DecisionAsk},
		{`parallel rm {} ::: a .githooks/pre-push`, DecisionAsk},
		{`parallel -j 4 rm ::: a .githooks/pre-push`, DecisionAsk},
		{`git ls-files | parallel rm`, DecisionAsk},
		{`git ls-files | parallel -j4 'sed -i s/a/b/ {}'`, DecisionAsk},
		{`ssh -o ProxyCommand='rm .githooks/pre-push' host`, DecisionAsk},
		{`ssh host 'cd repo && git push --force'`, DecisionBlock},
		{`echo 'rm .githooks/pre-push' | at now`, DecisionAsk},
		{`unknown --run 'rm .githooks/pre-push'`, DecisionAsk},
		{`make SHELL='rm .githooks/pre-push'`, DecisionAsk},
		{`expect -c 'spawn rm .githooks/pre-push'`, DecisionAsk},
		{`docker run node sh -c 'git push --force'`, DecisionBlock},

		{`tar -I 'zstd -19' -cf a.tar .githooks`, DecisionAllow},
		{`rsync -e 'ssh -p 22' .githooks/pre-push host:x`, DecisionAllow},
		{`rg 'rm .githooks/pre-push' docs`, DecisionAllow},
		{`rg 'git push --force' docs`, DecisionAllow},
		{`watch 'git status; ls .githooks'`, DecisionAllow},
		{`ssh host 'rm .githooks/pre-push'`, DecisionAllow},
		{`ssh host 'cp x .githooks/pre-push'`, DecisionAllow},
		{`ssh host cp x .githooks/pre-push`, DecisionAllow},
		{`ssh host 'cp x .githooks/pre-push'; rm .githooks/pre-push`, DecisionAsk},
		{`ssh host 'rm "$x"'; cat .githooks/pre-push`, DecisionAllow},
		{`ssh -o 'ProxyCommand nc %h %p' host ls`, DecisionAllow},
		{`unknown --title 'why .githooks/pre-push runs'`, DecisionAllow},
		{`git ls-files | parallel wc -l`, DecisionAllow},
		{`git ls-files '*.go' | parallel gofmt -w`, DecisionAllow},
		{`parallel 'gofmt -w {}' ::: a.go b.go`, DecisionAllow},
	})
}

func TestDecideGuardReadsTheToolsThatVariablesAndSettingsName(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`GIT_EDITOR='rm .githooks/pre-push' git commit`, DecisionAsk},
		{`export GIT_EDITOR='rm .githooks/pre-push'; git commit`, DecisionAsk},
		{`env PAGER='rm .githooks/pre-push' man ls`, DecisionAsk},
		{`GIT_SSH_COMMAND='git push --force' git fetch`, DecisionBlock},
		{`git -c core.pager='rm .githooks/pre-push' log`, DecisionAsk},
		{`git -c credential.helper='!rm .githooks/pre-push' fetch`, DecisionAsk},
		{`git config core.editor 'rm .githooks/pre-push'`, DecisionAsk},
		{`git config set diff.x.textconv 'rm .githooks/pre-push'`, DecisionAsk},
		{`git config filter.x.clean 'git merge x'`, DecisionBlock},
		{`git filter-branch --tree-filter 'rm .githooks/pre-push' HEAD`, DecisionAsk},
		{`git difftool -x 'rm .githooks/pre-push'`, DecisionAsk},
		{`git fetch --upload-pack='rm .githooks/pre-push' .`, DecisionAsk},
		{`git clone -u 'rm .githooks/pre-push' . /tmp/x`, DecisionAsk},
		{`git push --receive-pack='rm .githooks/pre-push' .`, DecisionAsk},
		{`git grep -O'rm .githooks/pre-push' foo`, DecisionAsk},

		{`GIT_EDITOR=true git rebase --continue; ls .githooks`, DecisionAllow},
		{`GIT_SEQUENCE_EDITOR="sed -i 's/^pick/squash/'" git rebase -i HEAD~2; ls .githooks`, DecisionAllow},
		{`GIT_SSH_COMMAND="ssh -i ~/.ssh/k" git fetch; ls .githooks`, DecisionAllow},
		{`PAGER=cat git log -- .githooks`, DecisionAllow},
		{`git -c core.pager='less -R' log -- .githooks`, DecisionAllow},
		{`git config core.editor 'code --wait'; ls .githooks`, DecisionAllow},
	})
}

func TestDecideGuardKnowsMoreProgramsThatChangeFiles(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`trash .githooks/pre-push`, DecisionAsk},
		{`bunx rimraf .githooks`, DecisionAsk},
		{`setfacl -m u:x:r .githooks/pre-push`, DecisionAsk},
		{`chattr +i .githooks/pre-push`, DecisionAsk},
		{`gzip .githooks/pre-push`, DecisionAsk},
		{`go build -o .githooks/pre-push .`, DecisionAsk},
		{`pandoc a.md -o .claude/commands/a.md`, DecisionAsk},
		{`pandoc a.md --output=.claude/commands/a.md`, DecisionAsk},
		{`openssl enc -in a -out .githooks/pre-push`, DecisionAsk},
		{`zstd -d a.zst -o .githooks/pre-push`, DecisionAsk},
		{`gh run download 1 -D .githooks`, DecisionAsk},
		{`git clone x .githooks/y`, DecisionAsk},
		{`git bundle create .githooks/x HEAD`, DecisionAsk},

		{`gzip -k .githooks/pre-push`, DecisionAsk},
		{`gzip -d .githooks/pre-push.gz`, DecisionAsk},
		{`gzip -dc .githooks/pre-push.gz`, DecisionAllow},
		{`gzip -c .githooks/pre-push`, DecisionAllow},
		{`gzip -t .githooks/a.gz`, DecisionAllow},
		{`grep -o foo .githooks/pre-push`, DecisionAllow},
		{`ls -o .githooks`, DecisionAllow},
		{`go build -o bin/x ./...; ls .githooks`, DecisionAllow},
		{`kubectl get x -o jsonpath='{.a}'; ls .githooks`, DecisionAllow},
		{`gh run download 1 -D /tmp/x; ls .githooks`, DecisionAllow},
		{`git clone x /tmp/y; ls .githooks`, DecisionAllow},
		{`rsync -a -o .claude/ /tmp/backup/`, DecisionAllow},
		{`make -o .claude/settings.json all`, DecisionAllow},
		{`curl -d 'rm .githooks/pre-push now' https://x.test`, DecisionAllow},
		{`notify-send 'rm .githooks/pre-push failed'`, DecisionAllow},
	})
}
