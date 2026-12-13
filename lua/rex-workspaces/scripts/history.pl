# Claude Code keeps a directory of transcripts per working directory, named
# after its path with everything but letters and digits made a dash. The name
# settles most; what may be a subdirectory (a/b) or another repository (a-b)
# is told apart by the path inside. Codex and Copilot CLI write theirs in one
# place, with the path inside. Codex's non-interactive runs (codex exec) and
# subagents are left out: no one talked there, and another agent often started
# them. The time is read from the last message, as a transcript is also written
# to without one.
#
# Arguments, in threes: an id, "at" or "under", and a directory. Prints the
# id, the time of the last message in or under that directory, and the agent.
# Of nested directories, the longest takes a transcript; one given for several
# ids, as for two repositories of the same name, counts for none.

use strict;
my %said = (
  "claude-code" => qr/^(?=.*"type":"(?:user|assistant)").*"timestamp":"([^"]+)"/,
  codex => qr/^\{"timestamp":"([^"]+)".*?"type":"(?:event_msg|response_item)"/,
  copilot => qr/^\{"type":"(?:user|assistant)\..*"timestamp":"([^"]+)"/,
);
my (%at, %under, %place, %files);
while (my ($id, $how, $dir) = splice @ARGV, 0, 3) {
  $dir =~ s/^~(?=\/)/$ENV{HOME}/;
  $place{$dir}{$id} = 1;
  utf8::decode($dir);
  $dir =~ s/[^A-Za-z0-9]/-/g;
  if ($how eq "at") { $at{$dir}{$id} = 1 } else { $under{"$dir-"}{$id} = 1 }
}
my @under = sort { length $b <=> length $a } keys %under;
sub only { my @ids = keys %{$_[0]}; @ids == 1 ? $ids[0] : undef }
sub by_path {
  my $dir = shift;
  while (defined $dir && $dir ne "") {
    return only($place{$dir}) if $place{$dir};
    $dir =~ s/\/[^\/]*$// or last;
  }
  return undef;
}
sub by_name {
  my ($name, $dir) = @_;
  return only($at{$name}) if $at{$name};
  for (@under) { return only($under{$_}) if index($name, $_) == 0 }
  for (my $part = $name; $part =~ s/-[^-]*$//;) {
    next unless $at{$part};
    for (glob "\Q$dir\E/*.jsonl") { return by_path($1) if head($_, 1 << 16) =~ /"cwd":"([^"]+)"/ }
    last;
  }
  return undef;
}
sub head { open my $h, "<", $_[0] or return ""; read $h, my $text, $_[1]; $text }
sub add { my ($id, $agent, @paths) = @_; push @{$files{$id}}, map { [(stat)[9] || 0, $_, $agent] } @paths }

my $claude = ($ENV{CLAUDE_CONFIG_DIR} || "$ENV{HOME}/.claude") . "/projects";
if (opendir my $d, $claude) {
  for my $name (readdir $d) {
    my $id = by_name($name, "$claude/$name");
    add($id, "claude-code", glob "\Q$claude/$name\E/*.jsonl") if defined $id;
  }
}
# Where a Codex or Copilot CLI session ran is read from the head of its file,
# which does not change once written, so it is kept in a cache: opening every
# file each time takes long where file access is slow, as under security
# software. An empty directory marks a session that is left out.
my $cache_dir = ($ENV{XDG_CACHE_HOME} || "$ENV{HOME}/.cache") . "/rex-workspaces";
my $cache_file = "$cache_dir/sessions.tsv";
my (%cached, %kept, $changed);
if (open my $h, "<", $cache_file) {
  while (<$h>) { chomp; my ($path, $dir) = split /\t/, $_, 2; $cached{$path} = $dir // "" }
}
# The directory a session ran in, or undef. read returns it, "" for a
# session left out, or undef while its head is not written yet, which is
# then read again next time.
sub where {
  my ($path, $read) = @_;
  my $dir = $cached{$path} // $read->();
  return undef unless defined $dir;
  $changed = 1 unless exists $cached{$path};
  $kept{$path} = $dir;
  return $dir eq "" ? undef : $dir;
}

my $codex = $ENV{CODEX_HOME} || "$ENV{HOME}/.codex";
for my $path (glob "\Q$codex\E/sessions/*/*/*/*.jsonl") {
  my $dir = where($path, sub {
    my $text = head($path, 8192);
    my ($source) = $text =~ /"source":("[^"]*"|\{)/;
    return undef unless $source;
    return "" if $source eq "{" || $source eq '"exec"';
    return $text =~ /"cwd":"([^"]+)"/ ? $1 : "";
  });
  my $id = defined $dir ? by_path($dir) : undef;
  add($id, "codex", $path) if defined $id;
}
my $copilot = $ENV{COPILOT_HOME} || "$ENV{HOME}/.copilot";
for my $session (glob "\Q$copilot\E/session-state/*") {
  next unless -s "$session/events.jsonl";
  my $dir = where("$session/workspace.yaml",
    sub { head("$session/workspace.yaml", 8192) =~ /^cwd: (.+)$/m ? $1 : undef });
  my $id = defined $dir ? by_path($dir) : undef;
  add($id, "copilot", "$session/events.jsonl") if defined $id;
}
if ($changed || keys %kept != keys %cached) {
  mkdir $cache_dir =~ s{/[^/]+$}{}r;
  mkdir $cache_dir;
  if (open my $h, ">", "$cache_file.$$") {
    print $h "$_\t$kept{$_}\n" for sort keys %kept;
    close $h and rename "$cache_file.$$", $cache_file;
  }
}

for my $id (keys %files) {
  my ($last, $who) = ("", "");
  my $left = 5;
  for (sort { $b->[0] <=> $a->[0] } @{$files{$id}}) {
    last if $left-- == 0;
    my $time = last_message($_->[1], $said{$_->[2]});
    ($last, $who) = ($time, $_->[2]) if $time gt $last;
  }
  print "$id\t$last\t$who\n" if $last;
}
sub last_message {
  my ($path, $said) = @_;
  open my $h, "<", $path or return "";
  my $size = -s $h;
  for my $part (1 << 16, 1 << 20) {
    seek $h, $size > $part ? $size - $part : 0, 0;
    read $h, my $text, $part;
    for (reverse split /\n/, $text) { return $1 if $_ =~ $said }
    last if $size <= $part;
  }
  return "";
}
