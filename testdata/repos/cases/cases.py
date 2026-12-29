import os
import subprocess
import sys

# Descriptor-relative path.
directory = os.open("data", os.O_RDONLY)
os.close(os.open("via_fd.txt", os.O_RDONLY, dir_fd=directory))
os.close(directory)

# Symbolic link.
open("link.txt").read()

# Created, renamed and then read: none of it is an input.
with open("out.tmp", "w") as out:
    out.write("generated")
os.rename("out.tmp", "out.txt")
open("out.txt").read()

# A tracked file renamed and read under its new name.
os.rename("before.txt", "after.txt")
open("after.txt").read()

# Absence and listing.
os.path.exists("missing.txt")
os.listdir("listed")

# Subprocess.
subprocess.run(["cat", "child.txt"], check=True, stdout=subprocess.DEVNULL)

sys.exit(3)
